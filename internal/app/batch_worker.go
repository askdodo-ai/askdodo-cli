package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	batchpkg "github.com/askdodo-ai/askdodo-cli/internal/batch"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/speech"
	"github.com/askdodo-ai/askdodo-cli/internal/video"
)

type batchResultWriter struct {
	store   *batchpkg.Store
	entry   batchpkg.Entry
	payload map[string]any
	written bool
}

func (writer *batchResultWriter) Write(raw []byte) (int, error) {
	if writer.written {
		return 0, fmt.Errorf("A batch result was already committed.")
	}
	var payload map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if decoder.Decode(&payload) != nil {
		return 0, fmt.Errorf("The item returned invalid structured output.")
	}
	if writer.entry.Kind == "chat" {
		if response, ok := payload["response"].(map[string]any); ok {
			text, _ := response["text"].(string)
			refusal, _ := response["refusal"].(string)
			if text != "" || refusal != "" {
				content := text
				if content == "" {
					content = refusal
				}
				path, err := batchpkg.PublishText(writer.entry.Output, content)
				if err != nil {
					return 0, err
				}
				payload["output"] = map[string]any{"path": path, "bytes": len([]byte(content))}
				response["text_saved"] = text != ""
				response["refusal_saved"] = refusal != ""
			}
			delete(response, "text")
			delete(response, "refusal")
		}
	}
	redacted, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("The result metadata could not be encoded.")
	}
	if err = writer.store.WriteResult(writer.entry.ID, append(redacted, '\n')); err != nil {
		return 0, err
	}
	writer.payload = payload
	writer.written = true
	return len(raw), nil
}

func runBatchWorkers(ctx context.Context, inv commands.Invocation, manifest batchpkg.Manifest, prepared []batchPrepared, store *batchpkg.Store, credential config.Credential) {
	queue := make(chan batchPrepared)
	var workers sync.WaitGroup
	var stop atomic.Bool
	for worker := 0; worker < inv.Batch.Concurrency; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for entry := range queue {
				if ctx.Err() != nil || stop.Load() {
					continue
				}
				if code := runBatchItem(ctx, inv, manifest, entry, store, credential); code != 0 {
					waiting := false
					for _, saved := range store.Snapshot().Entries {
						if saved.ID == entry.item.ID && saved.Status == "submitted" {
							waiting = true
						}
					}
					if !waiting {
						stop.Store(true)
					}
				}
			}
		}()
	}
	for _, entry := range prepared {
		if ctx.Err() != nil || stop.Load() {
			break
		}
		queue <- entry
	}
	close(queue)
	workers.Wait()
}
func runBatchItem(ctx context.Context, inv commands.Invocation, manifest batchpkg.Manifest, original batchPrepared, store *batchpkg.Store, credential config.Credential) int {
	opts := *inv.Batch
	opts.Execute = true
	current, _, code, err := prepareBatch(ctx, manifest, opts, map[string]bool{original.item.ID: true})
	if err != nil || len(current) != 1 || code != 0 {
		_ = store.Update(original.item.ID, "not_submitted", max(code, 3), "")
		return max(code, 3)
	}
	entry := current[0]
	if entry.inputDigest != original.inputDigest || entry.parameterDigest != original.parameterDigest {
		_ = store.Update(entry.item.ID, "not_submitted", 2, "")
		return 2
	}
	if entry.item.Kind == "video" {
		quote, err := video.NewClient().Quote(ctx, credential.Secret(), *entry.invocation.Quote)
		if err != nil {
			_ = store.Update(entry.item.ID, "not_submitted", 5, "")
			return 5
		}
		if err = applyBatchVideoQuote(&entry, quote); err != nil {
			_ = store.Update(entry.item.ID, "not_submitted", 4, "")
			return 4
		}
	}
	var output *speech.Output
	if entry.item.Kind == "speech" {
		output, err = speech.PrepareOutput(entry.item.Output)
		if err != nil {
			_ = store.Update(entry.item.ID, "not_submitted", 2, "")
			return 2
		}
		defer output.Close()
	}
	snapshot := store.Snapshot()
	var record batchpkg.Entry
	for _, candidate := range snapshot.Entries {
		if candidate.ID == entry.item.ID {
			record = candidate
			break
		}
	}
	if record.Status != "pending" && record.Status != "not_submitted" {
		return 3
	}
	if entry.item.Kind == "chat" {
		if err := checkBatchOutput(record.Output); err != nil {
			_ = store.Update(entry.item.ID, "not_submitted", 2, "")
			return 2
		}
	}
	if ctx.Err() != nil || time.Now().After(entry.prepared.expires) {
		_ = store.Update(entry.item.ID, "not_submitted", 3, "")
		return 3
	}
	if err := store.Update(entry.item.ID, "submitting", 0, ""); err != nil {
		return 5
	}
	entry.prepared.payload["credential_accessed"] = true
	entry.prepared.payload["credential_source"] = credential.Source
	entry.prepared.payload["batch_authorized"] = true
	writer := &batchResultWriter{store: store, entry: record}
	var returned error
	switch entry.item.Kind {
	case "chat":
		code, returned = executePreparedChat(ctx, entry.invocation, entry.prepared, credential.Secret(), writer)
	case "speech":
		code, returned = executePreparedSpeech(ctx, entry.invocation, entry.prepared, credential.Secret(), output, writer)
	case "image":
		directory, err := store.ItemDir(entry.item.ID)
		if err != nil {
			_ = store.Update(entry.item.ID, "not_submitted", 5, "")
			return 5
		}
		entry.invocation.Modality.JobsDir = directory
		code, returned = executePreparedImage(ctx, entry.invocation, entry.prepared, credential.Secret(), writer)
	case "video":
		directory, err := store.ItemDir(entry.item.ID)
		if err != nil {
			_ = store.Update(entry.item.ID, "not_submitted", 5, "")
			return 5
		}
		entry.invocation.Generate.JobsDir = directory
		entry.prepared.payload["note"] = "This video item was authorized as part of one batch confirmation. The quote is not a guaranteed final charge."
		request := video.QueueRequest{Model: entry.item.Model, Resolution: entry.item.Resolution, Duration: entry.invocation.Quote.Duration, Prompt: entry.input}
		code, returned = submitOnce(ctx, entry.invocation, credential, video.NewClient(), request, entry.prepared.payload, entry.prepared.expires, writer)
	}
	if returned != nil || !writer.written {
		_ = store.Update(entry.item.ID, "unknown", 5, "")
		return 5
	}
	status := batchResultState(writer.payload)
	if err := store.Update(entry.item.ID, status, code, entry.item.ID+".result.json"); err != nil {
		return 5
	}
	return code
}

func batchResultState(payload map[string]any) string {
	attempted := payload["request_attempted"] == true || payload["submission_attempted"] == true
	if payload["submitted"] == nil {
		return "unknown"
	}
	if payload["submitted"] == false {
		if !attempted {
			return "not_submitted"
		}
		return "failed"
	}
	if payload["job_complete"] == true {
		return "completed"
	}
	kind, _ := payload["kind"].(string)
	if kind == "chat" || kind == "audio_speech" {
		return "completed"
	}
	return "submitted"
}
func recoverBatchResults(store *batchpkg.Store) {
	for _, entry := range store.Snapshot().Entries {
		if payload, err := store.ReadResult(entry.ID); err == nil {
			if entry.ResultFile == "" || entry.Status == "submitting" || entry.Status == "pending" {
				code := 0
				if payload["complete"] == false {
					code = 3
				}
				if payload["submitted"] == nil {
					code = 5
				}
				_ = store.Update(entry.ID, batchResultState(payload), code, entry.ID+".result.json")
			}
		} else if entry.Status == "submitting" || !os.IsNotExist(err) {
			state := "unknown"
			if entry.Status == "completed" {
				state = "completed"
			}
			if entry.Status == "failed" {
				state = "failed"
			}
			_ = store.Update(entry.ID, state, 5, entry.ResultFile)
		}
	}
}

func batchStatusPayload(store *batchpkg.Store, kind, phase string) (map[string]any, int) {
	state := store.Snapshot()
	rows := make([]map[string]any, 0, len(state.Entries))
	complete := true
	code := 0
	for _, entry := range state.Entries {
		row := map[string]any{"id": entry.ID, "kind": entry.Kind, "model": entry.Model, "status": entry.Status, "budget_usd": entry.BudgetUSD, "exit_code": entry.Code, "output": nil, "result_file": nil}
		if entry.Output != "" {
			if info, err := os.Stat(entry.Output); err == nil && info.Mode().IsRegular() {
				row["output"] = entry.Output
			}
		}
		if payload, err := store.ReadResult(entry.ID); err == nil {
			row["result_file"] = filepath.Join(store.Dir(), entry.ID+".result.json")
			row["billing_request_id"] = payload["billing_request_id"]
			if payload["reason"] != nil {
				row["reason"] = payload["reason"]
			}
			if output, ok := payload["output"].(map[string]any); ok {
				row["output"] = output["path"]
			}
			if recovery, ok := payload["recovery"].(map[string]any); ok {
				if recovery["job_id"] != nil {
					row["server_job_id"] = recovery["job_id"]
				} else {
					row["server_job_id"] = recovery["queue_id"]
				}
			}
			if estimates, ok := payload["results"].([]any); ok && len(estimates) == 1 {
				if estimate, ok := estimates[0].(map[string]any); ok {
					row["estimated_usd"] = estimate["total_usd"]
				}
			}
		}
		if entry.Status == "unknown" {
			row["reason"] = "Submission outcome is unknown; never resubmit this item. Inspect its private records and explicit usage references."
		}
		if entry.Status != "completed" || entry.Code != 0 {
			complete = false
			code = batchPriority(code, max(entry.Code, 3))
		} else {
			code = batchPriority(code, entry.Code)
		}
		rows = append(rows, row)
	}
	history := map[string]any{}
	selected := make([]batchPrepared, 0, len(state.Entries))
	for _, entry := range state.Entries {
		selected = append(selected, batchPrepared{item: batchpkg.Item{ID: entry.ID}})
	}
	applyBatchAttempts(history, store, selected)
	counts := map[string]any{"attempted_count": history["attempted_count"], "submitted_count": history["submitted_count"], "uncertain_count": history["uncertain_count"], "not_submitted_count": history["not_submitted_count"]}
	return map[string]any{"schema_version": 1, "kind": kind, "phase": phase, "complete": complete, "submitted": false, "request_attempted": false, "credential_accessed": false, "read_only": true, "submission_summary": counts, "results": rows, "totals": map[string]any{"budget_usd": state.BudgetUSD}, "note": "This invocation reads private batch state and result metadata only; its top-level submission flags describe this invocation, while submission_summary describes recorded batch history. No private input or chat response body is printed. Uncertain or previously attempted items are never automatically dispatched again. Deduplication is limited to this canonical manifest path and selected state root."}, code
}
