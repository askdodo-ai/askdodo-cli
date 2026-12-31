package app

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"time"

	batchpkg "github.com/askdodo-ai/askdodo-cli/internal/batch"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/video"
)

func executeBatch(ctx context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	opts := *inv.Batch
	manifest, err := batchpkg.ReadManifest(opts.File)
	if err != nil {
		return 2, &commandError{2, err.Error(), "Use only trusted JSONL manifests with exact documented fields. No batch request was sent."}
	}
	var store *batchpkg.Store
	refreshCredentialRead := false
	if opts.Operation == "status" || opts.Operation == "resume" || opts.Execute {
		store, err = batchpkg.OpenStore(opts.StateDir, manifest)
		if err != nil {
			return 5, &commandError{5, err.Error(), "Retain the original manifest and state directory. Never bypass an active batch lock to repeat paid work."}
		}
		defer store.Close()
		if opts.Operation != "run" && !store.Exists() {
			return 3, &commandError{3, "No execution checkpoint exists for this manifest in the selected state directory.", "Estimate or preview first. A different manifest path or state root is a different deduplication boundary."}
		}
		if opts.Operation == "run" && store.Exists() {
			payload, code := batchStatusPayload(store, "batch_run", "already_recorded")
			payload["reason"] = "This manifest already has execution state. Run never pays for it again; use batch status or batch resume."
			return finishBatch(inv, stdout, payload, max(code, 3))
		}
		recoverBatchResults(store)
	}
	if opts.Operation == "status" {
		if opts.Refresh {
			used, refreshErr := refreshBatch(ctx, inv, manifest, store)
			refreshCredentialRead = used
			if err := refreshErr; err != nil {
				if typed, ok := err.(*commandError); ok {
					return typed.code, typed
				}
				return 5, &commandError{5, err.Error(), "Refresh only the existing job identities; do not resubmit uncertain work."}
			}
		}
		payload, code := batchStatusPayload(store, "batch_status", "local_status")
		payload["credential_accessed"] = refreshCredentialRead
		payload["refresh_requested"] = opts.Refresh
		return finishBatch(inv, stdout, payload, code)
	}
	var selected map[string]bool
	if opts.Operation == "resume" {
		state := store.Snapshot()
		selected = map[string]bool{}
		for _, entry := range state.Entries {
			if entry.Status == "pending" || entry.Status == "not_submitted" {
				selected[entry.ID] = true
			}
		}
		if opts.Refresh {
			used, refreshErr := refreshBatch(ctx, inv, manifest, store)
			refreshCredentialRead = used
			if err := refreshErr; err != nil {
				if typed, ok := err.(*commandError); ok {
					return typed.code, typed
				}
				return 5, &commandError{5, err.Error(), "Only existing jobs were queried; uncertain work was not repeated."}
			}
		}
		if len(selected) == 0 {
			payload, code := batchStatusPayload(store, "batch_resume", "nothing_unsubmitted")
			payload["credential_accessed"] = refreshCredentialRead
			payload["refresh_requested"] = opts.Refresh
			payload["reason"] = "No clearly unsubmitted items remain. Existing or uncertain work is never dispatched again."
			return finishBatch(inv, stdout, payload, code)
		}
		if opts.Execute {
			old, err := batchpkg.Money(state.BudgetUSD)
			now, parseErr := batchpkg.Money(opts.BudgetUSD)
			if err != nil || parseErr != nil || old.Cmp(now) != 0 {
				return 2, &commandError{2, "Resume requires the original total batch budget.", "Keep the original approved manifest and allocation; do not change already attempted work."}
			}
		}
	}
	prepared, totals, code, err := prepareBatch(ctx, manifest, opts, selected)
	if err != nil {
		return code, &commandError{code, err.Error(), "No paid request was sent. Fix the full preflight before execution."}
	}
	payload := batchPreviewPayload(batchStateName(opts.Operation), "preview", manifest, prepared, totals, code)
	payload["credential_accessed"] = refreshCredentialRead
	if store != nil && store.Exists() {
		if err := verifyBatchInputs(store, prepared); err != nil {
			return 2, &commandError{2, err.Error(), "Resume only the original private inputs and effective parameters; do not replace an uncertain request."}
		}
	}
	if code != 0 || !opts.Execute {
		return finishBatch(inv, stdout, payload, code)
	}
	if err := preflightBatchOutputs(prepared, store); err != nil {
		return 2, &commandError{2, err.Error(), "No credentials or paid requests were used; fix every selected destination first."}
	}
	credential, err := config.LoadCredential(inv.APIKeyFile)
	if err != nil {
		return 2, &commandError{2, err.Error(), "Select one private credential source; nothing was submitted."}
	}
	// Authenticated video quotes are free and checked for every video before any
	// paid request in the batch, then refreshed once more at item dispatch.
	for index := range prepared {
		if prepared[index].item.Kind != "video" {
			continue
		}
		quote, err := video.NewClient().Quote(ctx, credential.Secret(), *prepared[index].invocation.Quote)
		if err != nil {
			return 5, &commandError{5, "A required free video quote could not be confirmed. No paid batch request was sent.", "Retry only preflight; never resubmit existing batch items."}
		}
		if err := applyBatchVideoQuote(&prepared[index], quote); err != nil {
			return 4, &commandError{4, err.Error(), "The batch remains unsubmitted because its refreshed quote exceeds the per-item allocation."}
		}
	}
	if !store.Exists() {
		entries := make([]batchpkg.Entry, 0, len(prepared))
		for _, entry := range prepared {
			output := entry.item.Output
			if entry.item.Kind == "chat" && output == "" {
				output = filepath.Join(store.Dir(), entry.item.ID+".output.txt")
			}
			entries = append(entries, batchpkg.Entry{ID: entry.item.ID, Kind: entry.item.Kind, Model: entry.item.Model, Status: "pending", InputDigest: entry.inputDigest, ParametersDigest: entry.parameterDigest, BudgetUSD: entry.item.BudgetUSD, Output: output, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)})
		}
		if err := store.Initialize(manifest, opts.BudgetUSD, entries); err != nil {
			return 5, &commandError{5, err.Error(), "Nothing was submitted because recovery state could not be saved."}
		}
	}
	if !opts.AcceptPriceChange {
		approved, err := confirmPaidSummaryCount(ctx, batchPaymentSummary(prepared, opts), time.Now().Add(60*time.Second), len(prepared))
		if err != nil {
			return 2, &commandError{2, err.Error(), "The batch remains unsubmitted; confirmation is never read from manifest or prompt input."}
		}
		if !approved {
			payload, code := batchStatusPayload(store, "batch_run", "confirmation_declined")
			payload["reason"] = "The batch was not confirmed with PAY; no paid request was sent."
			return finishBatch(inv, stdout, payload, max(code, 4))
		}
	}
	runBatchWorkers(ctx, inv, manifest, prepared, store, credential)
	payload, code = batchStatusPayload(store, batchStateName(opts.Operation), "execution_finished")
	payload["credential_accessed"] = true
	payload["read_only"] = false
	applyBatchAttempts(payload, store, prepared)
	return finishBatch(inv, stdout, payload, code)
}

func verifyBatchInputs(store *batchpkg.Store, prepared []batchPrepared) error {
	known := map[string]batchpkg.Entry{}
	for _, entry := range store.Snapshot().Entries {
		known[entry.ID] = entry
	}
	for _, entry := range prepared {
		old, ok := known[entry.item.ID]
		if !ok || old.InputDigest != entry.inputDigest || entry.estimated != "" && old.ParametersDigest != entry.parameterDigest {
			return fmt.Errorf("A private input digest or effective parameter changed since the original batch checkpoint.")
		}
	}
	return nil
}
func batchPaymentSummary(prepared []batchPrepared, opts commands.BatchOptions) string {
	summary := fmt.Sprintf("PAID BATCH: %d requests, concurrency at most %d\nTotal batch budget USD: %s\nEvery item has an allocated budget cap; their sum cannot exceed the total.", len(prepared), opts.Concurrency, opts.BudgetUSD)
	for _, entry := range prepared {
		summary += fmt.Sprintf("\n%s: %s / %s / estimate USD %s / item budget USD %s", entry.item.ID, entry.item.Kind, entry.item.Model, entry.estimated, entry.item.BudgetUSD)
	}
	return summary + "\nCatalog estimates and free quotes are not server hard spending caps. Gateway/model overhead and final charges may be higher. Chat output is saved only in private result files, not printed as batch logs."
}
func applyBatchVideoQuote(entry *batchPrepared, quote video.Response) error {
	amount, err := batchpkg.Money(quote.QuoteUSD)
	if err != nil {
		return fmt.Errorf("The refreshed video quote is invalid.")
	}
	limit, err := batchpkg.Money(entry.item.BudgetUSD)
	if err != nil || amount.Cmp(limit) > 0 {
		return fmt.Errorf("A refreshed video quote exceeds its allocated budget.")
	}
	entry.estimated = quote.QuoteUSD
	payload, _, err := quotePayload(entry.invocation, quote, "batch_selected_key")
	if err != nil {
		return err
	}
	payload["kind"] = "video_generation"
	payload["generation_state"] = "batch_authorized"
	payload["quote_source"] = payload["source"]
	payload["quote_fetched_at"] = quote.FetchedAt
	payload["prompt_read"] = true
	payload["submission_attempted"] = false
	entry.prepared.payload = payload
	entry.prepared.expires, err = quoteExpiry(quote.FetchedAt)
	return err
}
func finishBatch(inv commands.Invocation, stdout io.Writer, payload map[string]any, code int) (int, error) {
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "The batch summary could not be written.", "Inspect the private state and result files; never resubmit uncertain items."}
	}
	return code, nil
}
