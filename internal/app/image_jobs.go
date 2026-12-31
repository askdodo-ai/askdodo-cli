package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/image"
	"github.com/askdodo-ai/askdodo-cli/internal/jobs"
)

func executeImageJob(ctx context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	if inv.ImageJob == nil {
		return 2, &commandError{2, "An image job operation is required.", "Choose image status or image download."}
	}
	identity, store, record, candidate, err := resolveImageJob(*inv.ImageJob)
	if err != nil {
		return 3, &commandError{3, err.Error(), "Preserve the existing image identity; do not repeat generation to recover a task."}
	}
	if store != nil {
		defer store.Close()
	}
	credential, err := config.LoadCredential(inv.APIKeyFile)
	if err != nil {
		return 2, &commandError{2, "A private credential source could not be loaded safely.", "Choose the configured environment key or one private key file."}
	}
	client := image.NewClient()
	status, timedOut, err := waitForImage(ctx, client, credential.Secret(), identity, inv.ImageJob.Wait)
	payload := imageJobPayload(inv.ImageJob.Operation, identity, record, status, candidate)
	if status.Status == "PROCESSING" || status.Status == "COMPLETED" {
		payload["job_id_candidate"] = false
		if store != nil && record.QueueID == "" {
			if _, err := store.Bind(record.ID, record.Model, identity.JobID); err != nil {
				payload["recovery_saved"] = false
				payload["complete"] = false
				payload["reason"] = "The candidate image task was found, but its confirmed identity could not be saved. Retain the server job ID; do not generate again."
				return finishImageJob(inv, stdout, payload, 5)
			}
			payload["results"].([]map[string]any)[0]["saved_state"] = "submitted"
		}
	}
	if err != nil {
		return failedImageRetrieval(inv, stdout, payload, store, record, err)
	}
	if timedOut {
		payload["wait_timed_out"] = true
		payload["complete"] = false
		payload["reason"] = "The bounded image wait ended before completion. Resume this same task; do not generate a replacement."
		return finishImageJob(inv, stdout, payload, 3)
	}
	if status.Status == "COMPLETED" && store != nil {
		if _, err := store.Update(record.ID, "completed", identity.JobID); err != nil {
			payload["recovery_saved"] = false
			payload["complete"] = false
			payload["reason"] = "The image completed, but its local final checkpoint could not be saved. Retain the existing server identity."
			return finishImageJob(inv, stdout, payload, 5)
		}
		payload["results"].([]map[string]any)[0]["saved_state"] = "completed"
	}
	if inv.ImageJob.Operation == "status" {
		return finishImageJob(inv, stdout, payload, 0)
	}
	if status.Status != "COMPLETED" {
		payload["complete"] = false
		payload["reason"] = "The image is still processing. No file was downloaded; resume the same task when ready."
		return finishImageJob(inv, stdout, payload, 3)
	}
	downloaded, err := client.Download(ctx, identity, status, inv.ImageJob.Output)
	if err != nil {
		payload["complete"] = false
		payload["reason"] = "The existing image could not be saved to the selected new file. No new generation was submitted."
		var problem *image.Error
		if errors.As(err, &problem) {
			payload["error"] = safeImageError(problem)
		}
		return finishImageJob(inv, stdout, payload, 5)
	}
	payload["download"] = map[string]any{"path": downloaded.Path, "bytes": downloaded.Bytes}
	return finishImageJob(inv, stdout, payload, 0)
}

func resolveImageJob(options commands.ImageJobOptions) (image.Identity, *jobs.Store, jobs.Record, bool, error) {
	identity := image.Identity{JobID: options.ID}
	if err := image.ValidateIdentity(identity); err != nil {
		return identity, nil, jobs.Record{}, false, fmt.Errorf("The image job ID is invalid.")
	}
	directory, err := imageJobDirectory(options.JobsDir)
	if err != nil {
		return identity, nil, jobs.Record{}, false, fmt.Errorf("The private image recovery directory could not be located.")
	}
	if _, err := os.Lstat(directory); os.IsNotExist(err) {
		return identity, nil, jobs.Record{}, false, nil
	} else if err != nil {
		return identity, nil, jobs.Record{}, false, fmt.Errorf("The private image recovery directory could not be read safely.")
	}
	// Server UUIDs need not be v4; local records are always v4 by construction.
	if options.ID[14] != '4' || !strings.ContainsRune("89ab", rune(options.ID[19])) {
		return identity, nil, jobs.Record{}, false, nil
	}
	store, err := openImageJobStore(directory)
	if err != nil {
		return identity, nil, jobs.Record{}, false, fmt.Errorf("The private image recovery directory could not be opened safely.")
	}
	record, err := store.Load(options.ID)
	if errors.Is(err, jobs.ErrNotFound) {
		store.Close()
		return identity, nil, jobs.Record{}, false, nil
	}
	if err != nil {
		store.Close()
		return identity, nil, record, false, fmt.Errorf("The local image recovery record could not be read safely.")
	}
	candidate := record.QueueID == ""
	if candidate {
		if record.State != "submitting" && record.State != "submission_unknown" {
			store.Close()
			return identity, nil, record, false, fmt.Errorf("This local record has no confirmed server image job. Preserve the record; do not submit again.")
		}
		identity.JobID = record.ID
	} else {
		identity.JobID = record.QueueID
	}
	return identity, store, record, candidate, nil
}

func waitForImage(ctx context.Context, client *image.Client, key string, identity image.Identity, wait time.Duration) (image.Response, bool, error) {
	var current image.Response
	deadline := time.Now().Add(wait)
	queryContext := ctx
	if wait > 0 {
		var cancel context.CancelFunc
		queryContext, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	for {
		if err := ctx.Err(); err != nil {
			return current, false, err
		}
		response, err := client.Status(queryContext, key, identity)
		if err != nil {
			if wait > 0 && queryContext.Err() == context.DeadlineExceeded && ctx.Err() == nil {
				return current, true, nil
			}
			var problem *image.Error
			if wait > 0 && errors.As(err, &problem) && !problem.Terminal && problem.RetryAfterSeconds > 0 && (problem.Kind == "rate_limit" || problem.Kind == "unavailable") {
				if !waitDelay(ctx, deadline, time.Duration(problem.RetryAfterSeconds)*time.Second) {
					if err := ctx.Err(); err != nil {
						return current, false, err
					}
					return current, true, nil
				}
				continue
			}
			return current, false, err
		}
		current = response
		if response.Status == "COMPLETED" || wait == 0 {
			return current, false, nil
		}
		delay := time.Duration(max(2, response.RetryAfterSeconds)) * time.Second
		if !waitDelay(ctx, deadline, delay) {
			if err := ctx.Err(); err != nil {
				return current, false, err
			}
			return current, true, nil
		}
	}
}

func imageJobPayload(operation string, identity image.Identity, record jobs.Record, status image.Response, candidate bool) map[string]any {
	var local, model any
	if record.ID != "" {
		local = record.ID
		model = record.Model
	}
	state := status.Status
	if state == "" {
		state = "UNKNOWN"
	}
	payload := map[string]any{
		"schema_version": 1, "kind": "image_job_" + operation, "source": image.StatusEndpoint + "{job_id}",
		"fetched_at": status.FetchedAt, "complete": true, "submitted": false, "job_complete": status.Status == "COMPLETED", "job_id_candidate": candidate,
		"results": []map[string]any{{"local_job_id": local, "model": model, "job_id": identity.JobID, "status": state,
			"job_complete": status.Status == "COMPLETED", "retry_after_seconds": status.RetryAfterSeconds, "saved_state": record.State}},
		"note": "This command resumes an existing image task. It never submits generation or displays private image links.",
	}
	if status.Status == "PROCESSING" || status.Status == "COMPLETED" {
		attachBillingReference(payload, identity.JobID)
	}
	return payload
}
func failedImageRetrieval(inv commands.Invocation, stdout io.Writer, payload map[string]any, store *jobs.Store, record jobs.Record, err error) (int, error) {
	payload["complete"] = false
	payload["reason"] = "The existing image status could not be confirmed. Preserve the identity and check the same task again; a missing status does not prove that no charge occurred."
	var problem *image.Error
	if errors.As(err, &problem) {
		payload["error"] = safeImageError(problem)
		if problem.Terminal {
			payload["reason"] = "The service marked the existing image task as a terminal failure. No generation was resubmitted."
			if store != nil {
				_, saveErr := store.Update(record.ID, "failed", record.QueueID)
				payload["recovery_saved"] = saveErr == nil
			}
		}
	}
	if errors.Is(err, context.Canceled) {
		payload["error"] = map[string]any{"kind": "canceled", "code": "request_canceled"}
	}
	return finishImageJob(inv, stdout, payload, 5)
}
func finishImageJob(inv commands.Invocation, stdout io.Writer, payload map[string]any, code int) (int, error) {
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "Cannot write image job output.", "Retain the saved image identity; never generate again to recover a task."}
	}
	return code, nil
}
