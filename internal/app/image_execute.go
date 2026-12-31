package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/image"
	"github.com/askdodo-ai/askdodo-cli/internal/jobs"
)

// executePreparedImage receives already authorized input and a fresh exact plan.
// The persisted UUID is a recovery candidate, never proof of server acceptance.
func executePreparedImage(ctx context.Context, inv commands.Invocation, prepared preparedModality, key string, stdout io.Writer) (int, error) {
	payload := prepared.payload
	if inv.Modality == nil || prepared.imagePlan == nil {
		return 5, &commandError{5, "The prepared image configuration is unavailable.", "No image request was submitted."}
	}
	if err := image.ValidatePrompt(prepared.input, *prepared.imagePlan); err != nil {
		payload["phase"] = "not_submitted"
		payload["generation_state"] = "not_submitted"
		payload["complete"] = false
		payload["reason"] = "The private image prompt is invalid or exceeds the published limit. No prompt content was displayed."
		return finishModality(inv, stdout, payload, 2)
	}
	store, err := openImageJobStore(inv.Modality.JobsDir)
	if err != nil {
		return stoppedImage(inv, stdout, payload, "The private image recovery directory could not be opened safely.", 5)
	}
	defer store.Close()
	record, err := store.Create(prepared.imagePlan.Model)
	if err != nil {
		return stoppedImage(inv, stdout, payload, "A private image recovery identity could not be saved.", 5)
	}
	setImageRecovery(payload, record, "", inv.Modality.JobsDir)
	if _, err := store.Update(record.ID, "submitting", ""); err != nil {
		payload["recovery_saved"] = false
		return stoppedImage(inv, stdout, payload, "The pre-submission image checkpoint could not be saved. Retain the local identity.", 5)
	}
	if ctx.Err() != nil || !time.Now().Before(prepared.expires) {
		_, saveErr := store.Update(record.ID, "failed", "")
		payload["recovery_saved"] = saveErr == nil
		reason := "The image estimate expired before submission. No image request was sent."
		code := 3
		if ctx.Err() != nil {
			reason = "The image operation was canceled before submission. No image request was sent."
			code = 5
		}
		return stoppedImage(inv, stdout, payload, reason, code)
	}
	attachBillingReference(payload, "")
	payload["submission_attempted"] = true
	payload["request_attempted"] = true
	payload["phase"] = "submitting"
	// Exactly one paid call. A failure can only be resolved through this task's
	// saved identity; neither this path nor the client resubmits the prompt.
	response, err := image.NewClient().Generate(ctx, key, prepared.input, *prepared.imagePlan, record.ID)
	if err != nil {
		return failedImageSubmission(inv, stdout, payload, store, record, err)
	}
	payload["submitted"] = true
	payload["input_uploaded"] = true
	payload["request_attempted"] = true
	payload["complete"] = true
	payload["phase"] = "submitted"
	payload["generation_state"] = "submitted"
	payload["job_complete"] = response.Status == "COMPLETED"
	if response.Status == "COMPLETED" {
		payload["phase"] = "completed"
		payload["generation_state"] = "completed"
	}
	payload["source"] = image.GenerateEndpoint
	payload["fetched_at"] = response.FetchedAt
	attachBillingReference(payload, response.JobID)
	payload["job_status"] = response.Status
	payload["note"] = "One image request was submitted once. The public catalog estimate is not a billing receipt. Resume this saved task with image status or image download; do not repeat generation to recover it."
	setImageRecovery(payload, record, response.JobID, inv.Modality.JobsDir)
	if _, err := store.Bind(record.ID, record.Model, response.JobID); err != nil {
		payload["recovery_saved"] = false
		payload["complete"] = false
		payload["reason"] = "The service returned an image job, but its identity could not be saved. Retain the displayed job ID and do not submit again."
		return finishModality(inv, stdout, payload, 5)
	}
	if response.Status == "COMPLETED" {
		if _, err := store.Update(record.ID, "completed", response.JobID); err != nil {
			payload["recovery_saved"] = false
			payload["complete"] = false
			payload["reason"] = "The service completed the image, but the final local checkpoint could not be saved. Resume the same server identity."
			return finishModality(inv, stdout, payload, 5)
		}
	}
	payload["recovery_saved"] = true
	return finishModality(inv, stdout, payload, 0)
}

func stoppedImage(inv commands.Invocation, stdout io.Writer, payload map[string]any, reason string, code int) (int, error) {
	payload["phase"] = "not_submitted"
	payload["generation_state"] = "not_submitted"
	payload["request_attempted"] = false
	payload["input_uploaded"] = false
	payload["complete"] = false
	payload["submitted"] = false
	payload["submission_attempted"] = false
	payload["reason"] = reason
	return finishModality(inv, stdout, payload, code)
}

func failedImageSubmission(inv commands.Invocation, stdout io.Writer, payload map[string]any, store *jobs.Store, record jobs.Record, err error) (int, error) {
	remoteID := ""
	uncertain := true
	var upstream *image.Error
	if errors.As(err, &upstream) {
		payload["error"] = safeImageError(upstream)
		uncertain = upstream.SubmissionUncertain
		if upstream.JobID != "" && image.ValidateIdentity(image.Identity{JobID: upstream.JobID}) == nil {
			remoteID = upstream.JobID
			uncertain = true
		}
	}
	state := "failed"
	if uncertain {
		state = "submission_unknown"
	}
	saved := true
	if remoteID != "" {
		if _, err := store.Bind(record.ID, record.Model, remoteID); err != nil {
			saved = false
		}
	}
	if _, err := store.Update(record.ID, state, remoteID); err != nil {
		saved = false
	}
	setImageRecovery(payload, record, remoteID, inv.Modality.JobsDir)
	payload["recovery_saved"] = saved
	payload["complete"] = false
	payload["generation_state"] = state
	payload["phase"] = state
	payload["request_attempted"] = true
	payload["input_uploaded"] = true
	payload["submitted"] = false
	if uncertain {
		payload["submitted"] = nil
		payload["input_uploaded"] = nil
	} else if upstream != nil && upstream.HTTPStatus == 0 {
		payload["phase"] = "not_submitted"
		payload["request_attempted"] = false
		payload["submission_attempted"] = false
		payload["input_uploaded"] = false
	}
	payload["reason"] = "The image submission outcome is uncertain or was rejected. The command did not retry. Preserve the recovery identity and query the existing task; do not generate again."
	return finishModality(inv, stdout, payload, 5)
}

func setImageRecovery(payload map[string]any, record jobs.Record, remoteID, directory string) {
	var remote any
	resumeID := record.ID
	if remoteID != "" {
		remote = remoteID
		if image.ValidateIdentity(image.Identity{JobID: remoteID}) == nil {
			resumeID = remoteID
		}
	}
	recovery := map[string]any{"local_job_id": record.ID, "idempotency_key": record.ID, "model": record.Model, "job_id": remote}
	// Both identifiers are validated UUIDs. Commands contain no private directory
	// path or unquoted user input, and prefer the service-confirmed identity.
	if image.ValidateIdentity(image.Identity{JobID: resumeID}) == nil {
		recovery["status_command"] = "askdodo image status " + resumeID
		recovery["download_command"] = "askdodo image download " + resumeID + " --output ./image.png"
	}
	if directory != "" {
		defaultDir, defaultErr := imageJobDirectory("")
		explicit, explicitErr := filepath.Abs(directory)
		if defaultErr != nil || explicitErr != nil || filepath.Clean(explicit) != filepath.Clean(defaultDir) {
			reminder := "When resuming, add the same --jobs-dir you selected to update its private recovery record; its path is intentionally omitted from these commands."
			recovery["jobs_dir_required"] = true
			recovery["jobs_directory_note"] = reminder
			note, _ := payload["note"].(string)
			if !strings.Contains(note, reminder) {
				payload["note"] = strings.TrimSpace(note + " " + reminder)
			}
		}
	}
	payload["recovery"] = recovery
	payload["recovery_saved"] = true
}

func imageJobDirectory(directory string) (string, error) {
	if directory != "" {
		return directory, nil
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "askdodo", "image-jobs"), nil
}
func openImageJobStore(directory string) (*jobs.Store, error) {
	directory, err := imageJobDirectory(directory)
	if err != nil {
		return nil, err
	}
	return jobs.NewStore(directory)
}
func safeImageError(problem *image.Error) map[string]any {
	return map[string]any{"kind": problem.Kind, "code": problem.Code, "http_status": problem.HTTPStatus, "retry_after_seconds": problem.RetryAfterSeconds, "terminal": problem.Terminal}
}
