package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/jobs"
	"github.com/askdodo-ai/askdodo-cli/internal/video"
)

const quoteLifetime = 60 * time.Second

func executeGenerate(ctx context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	credential, err := config.LoadCredential(inv.APIKeyFile)
	if err != nil {
		return 2, &commandError{2, err.Error(), "Choose one private credential source; never put an API key in command arguments."}
	}
	client := video.NewClient()
	quoted, err := client.Quote(ctx, credential.Secret(), *inv.Quote)
	if err != nil {
		return quoteFailure(err)
	}
	payload, code, err := quotePayload(inv, quoted, credential.Source)
	if err != nil {
		return 5, &commandError{5, "The quote service returned an invalid amount.", "No generation was submitted."}
	}
	payload["kind"] = "video_generation"
	payload["quote_source"] = payload["source"]
	payload["quote_fetched_at"] = payload["fetched_at"]
	payload["strict_spending_cap"] = false
	payload["submission_attempted"] = false
	payload["accepted_price_change"] = inv.Generate.AcceptPriceChange
	payload["prompt_read"] = false
	payload["generation_state"] = "preview"
	payload["note"] = "Free quote preview only; no prompt was read and no job was submitted. Paid execution requires an explicit budget and authorization. A quote check is not a server-enforced spending cap."
	if !inv.Generate.Execute {
		return finishGeneration(stdout, inv, payload, code)
	}
	payload["generation_state"] = "blocked"
	payload["complete"] = false
	payload["note"] = "One paid output was requested. The free quote is not a locked price or a hard spending cap; no job has been submitted."
	if code == 4 {
		payload["reason"] = "The quote exceeds the explicit budget. No prompt was read and no job will be submitted."
		return finishGeneration(stdout, inv, payload, 4)
	}
	expires, err := quoteExpiry(quoted.FetchedAt)
	if err != nil {
		return generationStopped(stdout, inv, payload, "quote_expired", "The quote timestamp is unavailable or expired; request a fresh quote.", 3)
	}
	prompt, read, err := readPrivatePrompt(ctx, *inv.Generate, expires)
	payload["prompt_read"] = read
	if err != nil {
		return generationInputStopped(stdout, inv, payload, err)
	}
	request := video.QueueRequest{Model: inv.Quote.Model, Resolution: inv.Quote.Resolution, Duration: inv.Quote.Duration, Prompt: prompt}
	if err := video.ValidateQueueRequest(request); err != nil {
		return generationStopped(stdout, inv, payload, "not_submitted", "The private prompt or video parameters are invalid; prompt content was not displayed.", 2)
	}
	if err := validateGenerationCatalog(ctx, inv, prompt); err != nil {
		return generationStopped(stdout, inv, payload, "not_submitted", err.Error(), 3)
	}
	if time.Now().After(expires) {
		return generationInputStopped(stdout, inv, payload, errQuoteExpired)
	}
	if !inv.Generate.AcceptPriceChange {
		approved, err := confirmPayment(ctx, payload, expires)
		if err != nil {
			return generationInputStopped(stdout, inv, payload, err)
		}
		if !approved {
			return generationStopped(stdout, inv, payload, "confirmation_declined", "Payment was not confirmed with PAY on a real terminal; no job was submitted.", 4)
		}
	}
	if time.Now().After(expires) {
		return generationStopped(stdout, inv, payload, "quote_expired", "The quote expired before submission. Run the command again to obtain a fresh quote; no job was submitted.", 3)
	}
	return submitOnce(ctx, inv, credential, client, request, payload, expires, stdout)
}

func quoteExpiry(fetchedAt string) (time.Time, error) {
	fetched, err := time.Parse(time.RFC3339, fetchedAt)
	if err != nil || fetched.After(time.Now().Add(5*time.Second)) {
		return time.Time{}, fmt.Errorf("invalid quote timestamp")
	}
	expires := fetched.Add(quoteLifetime)
	if time.Now().After(expires) {
		return time.Time{}, fmt.Errorf("quote expired")
	}
	return expires, nil
}

func submitOnce(ctx context.Context, inv commands.Invocation, credential config.Credential, client *video.Client, request video.QueueRequest, payload map[string]any, expires time.Time, stdout io.Writer) (int, error) {
	store, err := openJobStore(inv.Generate.JobsDir)
	if err != nil {
		return generationStopped(stdout, inv, payload, "not_submitted", "A private recovery record could not be opened. No job was submitted.", 5)
	}
	defer store.Close()
	record, err := store.Create(request.Model)
	if err != nil {
		return generationStopped(stdout, inv, payload, "not_submitted", "The recovery identity could not be saved. No job was submitted.", 5)
	}
	setRecovery(payload, record, record.Model, "")
	if _, err = store.Update(record.ID, "submitting", ""); err != nil {
		return generationStopped(stdout, inv, payload, "not_submitted", "The pre-submission checkpoint could not be saved. No job was submitted; retain the local recovery ID.", 5)
	}
	if time.Now().After(expires) || ctx.Err() != nil {
		_, saveErr := store.Update(record.ID, "failed", "")
		payload["recovery_saved"] = saveErr == nil
		if ctx.Err() != nil {
			return generationInputStopped(stdout, inv, payload, errPrivateInputCanceled)
		}
		return generationInputStopped(stdout, inv, payload, errQuoteExpired)
	}
	attachBillingReference(payload, "")
	payload["submission_attempted"] = true
	// Exactly one Queue call. A timeout, unknown result, or checkpoint failure is
	// resolved with status/recovery operations, never by resubmitting this request.
	queued, err := client.Queue(ctx, credential.Secret(), request, record.ID)
	if err != nil {
		return failedSubmission(stdout, inv, payload, store, record, err)
	}
	payload["submitted"] = true
	payload["complete"] = true
	payload["generation_state"] = "submitted"
	payload["source"] = video.QueueEndpoint
	payload["fetched_at"] = queued.FetchedAt
	attachBillingReference(payload, queued.QueueID)
	payload["note"] = "One paid request was submitted once. The quoted amount is not a guaranteed final charge. Use jobs status or jobs download with the saved identity; do not repeat generate to recover this job."
	setRecovery(payload, record, queued.Model, queued.QueueID)
	if _, err = store.Bind(record.ID, queued.Model, queued.QueueID); err != nil {
		payload["complete"] = false
		payload["recovery_saved"] = false
		payload["reason"] = "The service returned a job, but its identity could not be saved locally. Retain the displayed model and queue ID; do not submit again."
		return finishGeneration(stdout, inv, payload, 5)
	}
	payload["recovery_saved"] = true
	return finishGeneration(stdout, inv, payload, 0)
}

func failedSubmission(stdout io.Writer, inv commands.Invocation, payload map[string]any, store *jobs.Store, record jobs.Record, err error) (int, error) {
	var upstream *video.Error
	state := "submission_unknown"
	queueID := ""
	uncertain := true
	if errors.As(err, &upstream) {
		payload["error"] = safeJobError(upstream)
		uncertain = upstream.SubmissionUncertain
		if !uncertain {
			state = "failed"
		}
		candidate := video.Identity{Model: record.Model, QueueID: upstream.JobID}
		if upstream.JobID != "" && video.ValidateIdentity(candidate) == nil {
			queueID = upstream.JobID
			uncertain = true
			state = "submission_unknown"
			_, _ = store.Bind(record.ID, record.Model, queueID)
		}
	}
	_, saveErr := store.Update(record.ID, state, queueID)
	setRecovery(payload, record, record.Model, queueID)
	payload["recovery_saved"] = saveErr == nil
	payload["generation_state"] = state
	payload["source"] = video.QueueEndpoint
	payload["fetched_at"] = nil
	payload["submission_observed_at"] = time.Now().UTC().Format(time.RFC3339)
	payload["submitted"] = false
	if uncertain {
		payload["submitted"] = nil
	}
	payload["complete"] = false
	payload["billing_outcome"] = "unknown"
	payload["note"] = "One paid queue request was attempted once. Its outcome or charge could not be confirmed. Use the recovery identity to inspect status and account Usage; do not submit again."
	payload["reason"] = "The submission outcome could not be confirmed or was rejected. The command did not retry. Retain the recovery identity and check the existing job before taking any further action."
	if !uncertain {
		payload["reason"] = "The service rejected the submission. The command did not retry; the local recovery identity is retained."
	}
	if queueID != "" {
		payload["reason"] = "The service reported a job identity with an error. The job may have failed or be awaiting a refund; inspect its status and account Usage before taking any further action."
	}
	return finishGeneration(stdout, inv, payload, 5)
}

func setRecovery(payload map[string]any, record jobs.Record, model, queueID string) {
	var remote any
	if queueID != "" {
		remote = queueID
	}
	payload["recovery"] = map[string]any{"local_job_id": record.ID, "idempotency_key": record.ID, "model": model, "queue_id": remote}
	if queueID != "" {
		payload["recovery"].(map[string]any)["status_command"] = "askdodo jobs status --model " + model + " --queue-id " + queueID
	} else {
		payload["recovery"].(map[string]any)["status_command"] = "askdodo jobs status " + record.ID
	}
	payload["recovery_saved"] = true
}

func generationStopped(stdout io.Writer, inv commands.Invocation, payload map[string]any, state, reason string, code int) (int, error) {
	payload["generation_state"] = state
	payload["reason"] = reason
	return finishGeneration(stdout, inv, payload, code)
}

func generationInputStopped(stdout io.Writer, inv commands.Invocation, payload map[string]any, err error) (int, error) {
	state, code := "not_submitted", 2
	if errors.Is(err, errQuoteExpired) {
		state, code = "quote_expired", 3
	}
	if errors.Is(err, errPrivateInputCanceled) {
		state, code = "canceled", 5
	}
	return generationStopped(stdout, inv, payload, state, err.Error(), code)
}

func finishGeneration(stdout io.Writer, inv commands.Invocation, payload map[string]any, code int) (int, error) {
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "Cannot write command output.", "Use jobs list to find any locally saved recovery identity; never resubmit an uncertain job."}
	}
	return code, nil
}
