package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/jobs"
	"github.com/askdodo-ai/askdodo-cli/internal/video"
)

func openJobStore(directory string) (*jobs.Store, error) {
	if directory == "" {
		var err error
		directory, err = jobs.DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	return jobs.NewStore(directory)
}

func executeJob(ctx context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	if inv.Job.Operation == "list" {
		return listJobs(inv, stdout)
	}
	identity, store, record, err := resolveJob(*inv.Job)
	if err != nil {
		return 3, &commandError{3, err.Error(), "Use jobs list to find the saved identity, or provide --model and a real server queue UUID. Never repeat generate to recover an existing job."}
	}
	if store != nil {
		defer store.Close()
	}
	credential, err := config.LoadCredential(inv.APIKeyFile)
	if err != nil {
		return 2, &commandError{2, err.Error(), "Choose one private credential source; no job was submitted or resubmitted."}
	}
	client := video.NewClient()
	status, timedOut, err := waitForJob(ctx, client, credential.Secret(), identity, inv.Job.Wait)
	payload := jobPayload(inv.Job.Operation, identity, record, status)
	if status.Status == "PROCESSING" || status.Status == "COMPLETED" {
		attachBillingReference(payload, identity.QueueID)
	}
	payload["queue_id_candidate"] = record.ID != "" && record.QueueID == ""
	if status.Status == "PROCESSING" || status.Status == "COMPLETED" {
		payload["queue_id_candidate"] = false
		if store != nil && record.QueueID == "" {
			if _, saveErr := store.Bind(record.ID, identity.Model, identity.QueueID); saveErr != nil {
				payload["recovery_saved"] = false
				payload["reason"] = "The candidate identity was retrieved, but could not be saved locally. Retain the displayed model and queue UUID; do not generate again."
				return finishJob(inv, stdout, payload, 5)
			}
			payload["results"].([]map[string]any)[0]["saved_state"] = "submitted"
		}
	}
	if err != nil {
		return failedRetrieval(inv, stdout, payload, store, record, err)
	}
	if timedOut {
		payload["wait_timed_out"] = true
		payload["complete"] = false
		payload["reason"] = "The bounded wait ended before completion; resume the same job, do not resubmit it."
		return finishJob(inv, stdout, payload, 3)
	}
	if status.Status == "COMPLETED" && store != nil {
		if _, err := store.Update(record.ID, "completed", identity.QueueID); err != nil {
			payload["recovery_saved"] = false
			payload["reason"] = "The completed status could not be saved locally. The server identity remains available for recovery."
			return finishJob(inv, stdout, payload, 5)
		}
		payload["results"].([]map[string]any)[0]["saved_state"] = "completed"
	}
	if inv.Job.Operation == "status" {
		return finishJob(inv, stdout, payload, 0)
	}
	if status.Status != "COMPLETED" {
		payload["complete"] = false
		payload["reason"] = "The job is still processing; no download was started. Resume this same identity when ready."
		return finishJob(inv, stdout, payload, 3)
	}
	downloaded, err := client.Download(ctx, identity, status, inv.Job.Output)
	if err != nil {
		payload["complete"] = false
		var upstream *video.Error
		if errors.As(err, &upstream) {
			payload["error"] = safeJobError(upstream)
		}
		payload["reason"] = "The existing job could not be downloaded to the selected new file. No generation request was sent."
		return finishJob(inv, stdout, payload, 5)
	}
	payload["download"] = map[string]any{"path": downloaded.Path, "bytes": downloaded.Bytes}
	return finishJob(inv, stdout, payload, 0)
}

func resolveJob(options commands.JobOptions) (video.Identity, *jobs.Store, jobs.Record, error) {
	if options.LocalID == "" {
		identity := video.Identity{Model: options.Model, QueueID: options.QueueID}
		return identity, nil, jobs.Record{}, video.ValidateIdentity(identity)
	}
	store, err := openJobStore(options.JobsDir)
	if err != nil {
		return video.Identity{}, nil, jobs.Record{}, fmt.Errorf("The private job directory could not be opened safely.")
	}
	record, err := store.Load(options.LocalID)
	if err != nil {
		store.Close()
		return video.Identity{}, nil, jobs.Record{}, fmt.Errorf("The local recovery record could not be read safely.")
	}
	if record.QueueID == "" && record.State != "submitting" && record.State != "submission_unknown" {
		store.Close()
		return video.Identity{}, nil, record, fmt.Errorf("The saved submission has no confirmed server queue UUID. Retain the local ID and idempotency key for service-side verification; do not submit again.")
	}
	identity := video.Identity{Model: record.Model, QueueID: record.QueueID}
	if identity.QueueID == "" {
		identity.QueueID = record.ID
	}
	if err := video.ValidateIdentity(identity); err != nil {
		store.Close()
		return identity, nil, record, fmt.Errorf("The saved server identity is invalid; do not submit again.")
	}
	return identity, store, record, nil
}

func listJobs(inv commands.Invocation, stdout io.Writer) (int, error) {
	directory := inv.Job.JobsDir
	if directory == "" {
		var err error
		directory, err = jobs.DefaultDir()
		if err != nil {
			return 2, &commandError{2, "The user job directory could not be located.", "Select --jobs-dir explicitly."}
		}
	}
	records := []jobs.Record{}
	if _, err := os.Lstat(directory); !os.IsNotExist(err) {
		store, err := jobs.NewStore(directory)
		if err != nil {
			return 5, &commandError{5, "The private job directory could not be opened safely.", "Use an owner-private directory and do not change existing recovery records."}
		}
		defer store.Close()
		records, err = store.List()
		if err != nil {
			return 5, &commandError{5, "The private recovery records could not be read safely.", "Do not remove or overwrite existing recovery information."}
		}
	}
	results := make([]map[string]any, 0, len(records))
	for _, record := range records {
		results = append(results, map[string]any{"local_job_id": record.ID, "model": record.Model, "queue_id": record.QueueID, "state": record.State, "created_at": record.CreatedAt, "updated_at": record.UpdatedAt})
	}
	payload := map[string]any{"schema_version": 1, "kind": "local_jobs", "complete": true, "submitted": false, "offline": true, "results": results, "note": "Private local recovery records only. No credentials were read and no network request was sent."}
	return finishJob(inv, stdout, payload, 0)
}

func waitForJob(ctx context.Context, client *video.Client, key string, identity video.Identity, wait time.Duration) (video.JobResponse, bool, error) {
	var current video.JobResponse
	deadline := time.Now().Add(wait)
	queryContext := ctx
	var cancel context.CancelFunc
	if wait > 0 {
		queryContext, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	for {
		if err := ctx.Err(); err != nil {
			return current, false, err
		}
		response, err := client.Retrieve(queryContext, key, identity)
		if err != nil {
			if wait > 0 && queryContext.Err() == context.DeadlineExceeded && ctx.Err() == nil {
				return current, true, nil
			}
			var upstream *video.Error
			if wait > 0 && errors.As(err, &upstream) && !upstream.Terminal && (upstream.Kind == "rate_limit" || upstream.Kind == "unavailable") {
				delay := max(2, upstream.RetryAfterSeconds)
				if !waitDelay(ctx, deadline, time.Duration(delay)*time.Second) {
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

func waitDelay(ctx context.Context, deadline time.Time, delay time.Duration) bool {
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return false
	}
	exhausted := delay >= remaining
	if exhausted {
		delay = remaining
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return !exhausted && time.Now().Before(deadline)
	}
}

func jobPayload(operation string, identity video.Identity, record jobs.Record, status video.JobResponse) map[string]any {
	var local any
	if record.ID != "" {
		local = record.ID
	}
	state := status.Status
	if state == "" {
		state = "UNKNOWN"
	}
	result := map[string]any{"local_job_id": local, "model": identity.Model, "queue_id": identity.QueueID, "status": state, "job_complete": status.Status == "COMPLETED", "fetched_at": status.FetchedAt, "retry_after_seconds": status.RetryAfterSeconds, "saved_state": record.State}
	if status.ExecutionDurationMillis != "" {
		result["execution_duration_ms"] = status.ExecutionDurationMillis
	}
	if status.AverageExecutionMillis != "" {
		result["average_execution_ms"] = status.AverageExecutionMillis
	}
	return map[string]any{"schema_version": 1, "kind": "video_job_" + operation, "source": video.RetrieveEndpoint, "fetched_at": status.FetchedAt, "complete": true, "submitted": false, "results": []map[string]any{result}, "note": "This command resumes an existing job. It never sends a generation request and does not display private download links."}
}

func failedRetrieval(inv commands.Invocation, stdout io.Writer, payload map[string]any, store *jobs.Store, record jobs.Record, err error) (int, error) {
	payload["complete"] = false
	payload["reason"] = "The existing job status could not be retrieved. Retry this identity and inspect account Usage; a missing status does not prove that no charge occurred. Do not resubmit generation."
	var upstream *video.Error
	if errors.Is(err, context.Canceled) {
		payload["error"] = map[string]any{"kind": "canceled", "code": "request_canceled"}
		payload["reason"] = "The status operation was canceled. The recovery identity is retained; no generation was submitted or resubmitted."
	}
	if errors.As(err, &upstream) {
		payload["error"] = safeJobError(upstream)
	}
	if upstream != nil && upstream.Terminal {
		payload["reason"] = "The service marked this job as a terminal failure. Its recovery identity is retained; no generation was resubmitted."
		if store != nil {
			_, saveErr := store.Update(record.ID, "failed", record.QueueID)
			payload["recovery_saved"] = saveErr == nil
		}
	}
	return finishJob(inv, stdout, payload, 5)
}

func safeJobError(upstream *video.Error) map[string]any {
	return map[string]any{"kind": upstream.Kind, "code": upstream.Code, "http_status": upstream.HTTPStatus, "retry_after_seconds": upstream.RetryAfterSeconds, "terminal": upstream.Terminal}
}

func finishJob(inv commands.Invocation, stdout io.Writer, payload map[string]any, code int) (int, error) {
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "Cannot write job output.", "Retain the existing identity and never resubmit to recover a job."}
	}
	return code, nil
}
