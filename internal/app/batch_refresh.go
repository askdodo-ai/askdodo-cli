package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	batchpkg "github.com/askdodo-ai/askdodo-cli/internal/batch"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/image"
	"github.com/askdodo-ai/askdodo-cli/internal/jobs"
	"github.com/askdodo-ai/askdodo-cli/internal/video"
)

func checkBatchOutput(path string) error {
	if path == "" {
		return fmt.Errorf("A private output path is missing.")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return fmt.Errorf("An output path already exists or is unavailable.")
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return fmt.Errorf("The output parent must exist.")
	}
	return nil
}
func applyBatchAttempts(payload map[string]any, store *batchpkg.Store, prepared []batchPrepared) {
	attempted, submitted, unknown, unsubmitted := 0, 0, 0, 0
	selected := map[string]bool{}
	for _, entry := range prepared {
		selected[entry.item.ID] = true
	}
	for _, entry := range store.Snapshot().Entries {
		if !selected[entry.ID] {
			continue
		}
		result, err := store.ReadResult(entry.ID)
		if err != nil {
			if entry.Status == "completed" || entry.Status == "submitted" {
				attempted++
				submitted++
			} else if entry.Status == "failed" {
				attempted++
				unknown++
			} else if entry.Status == "unknown" || entry.Status == "submitting" {
				unknown++
			} else {
				unsubmitted++
			}
			continue
		}
		if result["request_attempted"] == true || result["submission_attempted"] == true {
			attempted++
		}
		if result["submitted"] == true {
			submitted++
		} else if result["submitted"] == nil {
			unknown++
		} else {
			unsubmitted++
		}
	}
	payload["request_attempted"] = attempted > 0
	payload["submitted"] = submitted > 0
	if unknown > 0 {
		payload["submitted"] = nil
		if attempted == 0 {
			payload["request_attempted"] = nil
		}
	}
	payload["attempted_count"] = attempted
	payload["submitted_count"] = submitted
	payload["uncertain_count"] = unknown
	payload["not_submitted_count"] = unsubmitted
	payload["note"] = "This invocation completed one explicitly authorized dispatch pass. Counts distinguish confirmed requests from unknown outcomes; do not rerun attempted items. Chat responses are retained only in private output files, never in state logs."
}

func refreshBatch(ctx context.Context, inv commands.Invocation, manifest batchpkg.Manifest, store *batchpkg.Store) (bool, error) {
	items := map[string]batchpkg.Item{}
	for _, item := range manifest.Items {
		items[item.ID] = item
	}
	needed := false
	for _, entry := range store.Snapshot().Entries {
		if refreshableEntry(entry, items[entry.ID]) {
			needed = true
		}
	}
	if !needed {
		return false, nil
	}
	credential, err := config.LoadCredential(inv.APIKeyFile)
	if err != nil {
		return false, &commandError{2, err.Error(), "Explicit refresh requires a selected credential; no paid request was sent."}
	}
	refreshContext := ctx
	if inv.Batch.Wait > 0 {
		var cancel context.CancelFunc
		refreshContext, cancel = context.WithTimeout(ctx, inv.Batch.Wait)
		defer cancel()
	}
	for _, entry := range store.Snapshot().Entries {
		if refreshContext.Err() != nil {
			break
		}
		item := items[entry.ID]
		if !refreshableEntry(entry, item) {
			continue
		}
		if err := refreshBatchEntry(refreshContext, inv, entry, item, store, credential); err != nil {
			return true, err
		}
	}
	return true, nil
}
func refreshableEntry(entry batchpkg.Entry, item batchpkg.Item) bool {
	if entry.Kind != "image" && entry.Kind != "video" {
		return false
	}
	if entry.Status == "submitted" || entry.Status == "unknown" || entry.Status == "submitting" {
		return true
	}
	// A confirmed remote completion may still require an explicitly selected file.
	if entry.Status == "completed" && item.Output != "" {
		info, err := os.Stat(item.Output)
		return err != nil || !info.Mode().IsRegular() || entry.Code != 0
	}
	return false
}

func refreshBatchEntry(ctx context.Context, inv commands.Invocation, entry batchpkg.Entry, item batchpkg.Item, store *batchpkg.Store, credential config.Credential) error {
	directory := filepath.Join(store.Dir(), entry.ID+".jobs")
	private, err := jobs.NewStore(directory)
	if err != nil {
		return nil
	}
	defer private.Close()
	records, err := private.List()
	if err != nil || len(records) != 1 {
		return nil
	}
	record := records[0]
	identifier := record.QueueID
	candidate := identifier == ""
	if candidate {
		identifier = record.ID
	}
	result, readErr := store.ReadResult(entry.ID)
	if readErr != nil {
		result = map[string]any{"kind": entry.Kind + "_generation", "submitted": nil, "complete": false, "request_attempted": true}
	}
	var status string
	var complete bool
	var responseImage image.Response
	var responseVideo video.JobResponse
	var statusError error
	wait := time.Duration(0)
	if inv.Batch.Wait > 0 {
		if deadline, ok := ctx.Deadline(); ok {
			wait = max(time.Duration(0), time.Until(deadline))
		}
	}
	if entry.Kind == "image" {
		identity := image.Identity{JobID: identifier}
		if image.ValidateIdentity(identity) != nil {
			return nil
		}
		responseImage, _, statusError = waitForImage(ctx, image.NewClient(), credential.Secret(), identity, wait)
		status = responseImage.Status
		if statusError == nil && responseImage.JobID != "" {
			identifier = responseImage.JobID
			candidate = false
			if record.QueueID == "" {
				_, _ = private.Bind(record.ID, record.Model, identifier)
			}
		}
	} else {
		identity := video.Identity{Model: record.Model, QueueID: identifier}
		if video.ValidateIdentity(identity) != nil {
			return nil
		}
		responseVideo, _, statusError = waitForJob(ctx, video.NewClient(), credential.Secret(), identity, wait)
		status = responseVideo.Status
	}
	if statusError != nil {
		terminal := false
		var imageError *image.Error
		var videoError *video.Error
		if errors.As(statusError, &imageError) {
			terminal = imageError.Terminal
			result["refresh_error"] = safeImageError(imageError)
		}
		if errors.As(statusError, &videoError) {
			terminal = videoError.Terminal
			result["refresh_error"] = safeJobError(videoError)
		}
		result["reason"] = "The existing task could not be refreshed. A missing/failed read does not prove no charge; do not generate it again."
		result["complete"] = false
		state := entry.Status
		if terminal && state != "completed" {
			state = "failed"
		}
		return persistBatchRefresh(store, entry, result, state, 5)
	}
	if status != "PROCESSING" && status != "COMPLETED" {
		return nil
	}
	complete = status == "COMPLETED"
	if entry.Status == "completed" && !complete {
		result["reason"] = "The saved terminal completion is retained despite a conflicting service status. No generation was repeated."
		return persistBatchRefresh(store, entry, result, "completed", 5)
	}
	result["submitted"] = true
	result["job_status"] = status
	result["job_complete"] = complete
	result["complete"] = complete
	if entry.Kind == "image" {
		result["recovery"] = map[string]any{"local_job_id": record.ID, "job_id": identifier, "status_command": "askdodo image status " + identifier}
	} else {
		result["recovery"] = map[string]any{"local_job_id": record.ID, "model": record.Model, "queue_id": identifier, "status_command": "askdodo jobs status --model " + record.Model + " --queue-id " + identifier}
	}
	if !candidate {
		attachBillingReference(result, identifier)
	}
	state, code := "submitted", 3
	if complete {
		state = "completed"
		code = 0
	}
	if complete && item.Output != "" {
		if knownBatchOutput(result, item.Output) {
			result["download_pending"] = false
		} else if _, err := os.Lstat(item.Output); !os.IsNotExist(err) {
			result["download_pending"] = true
			result["complete"] = false
			result["reason"] = "The selected output exists without a matching saved download receipt. It was not overwritten; move it aside explicitly before refreshing again."
			code = 5
			if entry.Status != "completed" {
				state = "submitted"
			}
		} else {
			var path string
			var size int64
			if entry.Kind == "image" {
				media, err := image.NewClient().Download(ctx, image.Identity{JobID: identifier}, responseImage, item.Output)
				if err != nil {
					statusError = err
				} else {
					path, size = media.Path, media.Bytes
				}
			} else {
				media, err := video.NewClient().Download(ctx, video.Identity{Model: record.Model, QueueID: identifier}, responseVideo, item.Output)
				if err != nil {
					statusError = err
				} else {
					path, size = media.Path, media.Bytes
				}
			}
			if statusError != nil {
				result["download_pending"] = true
				result["complete"] = false
				result["reason"] = "The remote task completed but its output could not be saved. Refresh the same task to retry only the download; never regenerate it."
				code = 5
				if entry.Status != "completed" {
					state = "submitted"
				}
			} else {
				result["output"] = map[string]any{"path": path, "bytes": size}
				result["download_pending"] = false
				delete(result, "reason")
			}
		}
	}
	return persistBatchRefresh(store, entry, result, state, code)
}
func knownBatchOutput(result map[string]any, path string) bool {
	output, ok := result["output"].(map[string]any)
	if !ok || output["path"] != path {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	switch size := output["bytes"].(type) {
	case json.Number:
		value, err := size.Int64()
		return err == nil && value == info.Size()
	case int64:
		return size == info.Size()
	case int:
		return int64(size) == info.Size()
	}
	return false
}
func persistBatchRefresh(store *batchpkg.Store, entry batchpkg.Entry, result map[string]any, state string, code int) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("The refreshed result could not be encoded.")
	}
	if err = store.ReplaceResult(entry.ID, append(raw, '\n')); err != nil {
		return err
	}
	return store.Update(entry.ID, state, code, entry.ID+".result.json")
}
