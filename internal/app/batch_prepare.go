package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	batchpkg "github.com/askdodo-ai/askdodo-cli/internal/batch"
	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/image"
	"github.com/askdodo-ai/askdodo-cli/internal/speech"
	"github.com/askdodo-ai/askdodo-cli/internal/video"
)

type batchPrepared struct {
	item            batchpkg.Item
	invocation      commands.Invocation
	prepared        preparedModality
	input           string
	estimated       string
	inputDigest     string
	parameterDigest string
	reason          string
	code            int
}

func (batchPrepared) String() string   { return "batchPrepared[private input redacted]" }
func (batchPrepared) GoString() string { return "batchPrepared[private input redacted]" }

type batchCatalog struct {
	rows     []map[string]any
	metadata map[string]any
}

func prepareBatch(ctx context.Context, manifest batchpkg.Manifest, opts commands.BatchOptions, selected map[string]bool) ([]batchPrepared, map[string]any, int, error) {
	defaults, err := config.LoadDefaults()
	if err != nil {
		return nil, nil, 2, fmt.Errorf("Safe local defaults could not be read; no batch request was sent.")
	}
	catalogs := map[string]batchCatalog{}
	prepared := make([]batchPrepared, 0, len(manifest.Items))
	estimated := new(big.Rat)
	allocated := new(big.Rat)
	complete := true
	code := 0
	for _, original := range manifest.Items {
		if selected != nil && !selected[original.ID] {
			continue
		}
		item := original
		if item.Kind == "chat" {
			if !item.MaxTokensSet {
				if value, _, found := defaults.Get("max_tokens"); found {
					maximum, err := strconv.Atoi(value)
					if err != nil || maximum < 1 || maximum > 1000000 {
						return nil, nil, 2, fmt.Errorf("The output-token default is invalid.")
					}
					item.MaxTokens = maximum
				}
			}
			for _, preference := range []struct {
				name   string
				set    bool
				target *bool
			}{{"require_zdr", item.RequireZDRSet, &item.RequireZDR}, {"require_tee", item.RequireTEESet, &item.RequireTEE}} {
				if preference.set {
					continue
				}
				if value, _, found := defaults.Get(preference.name); found {
					parsed, err := strconv.ParseBool(value)
					if err != nil {
						return nil, nil, 2, fmt.Errorf("A chat privacy default is invalid.")
					}
					*preference.target = parsed
				}
			}
		}
		entry := batchPrepared{item: item}
		raw, _ := json.Marshal(item)
		entry.parameterDigest = batchpkg.InputDigest(string(raw))
		if item.PromptFile != "" {
			entry.input, err = readLocalInput(ctx, item.PromptFile, false)
			if err != nil {
				entry.reason = "The selected private input is unavailable or invalid."
				entry.code = 2
			}
		}
		entry.inputDigest = batchpkg.InputDigest(entry.input)
		if opts.Execute && entry.code == 0 {
			if item.PromptFile == "" {
				entry.reason = "Paid batch items require an explicit prompt_file."
				entry.code = 2
			}
			if item.BudgetUSD == "" {
				entry.reason = "Each paid batch item requires its own explicit budget_usd."
				entry.code = 2
			}
			if item.Kind == "speech" && item.Output == "" {
				entry.reason = "Paid speech requires a new output path."
				entry.code = 2
			}
		}
		if item.Output != "" && entry.code == 0 {
			info, err := os.Lstat(item.Output)
			if err == nil || !os.IsNotExist(err) {
				entry.reason = "An output path already exists or cannot be checked; nothing will replace it."
				entry.code = 2
			} else if parent, err := os.Stat(filepath.Dir(item.Output)); err != nil || !parent.IsDir() {
				entry.reason = "Each output parent directory must already exist."
				entry.code = 2
			}
			_ = info
		}
		if entry.code == 0 {
			kind := map[string]string{"chat": "text", "image": "image", "speech": "audio", "video": "video"}[item.Kind]
			catalogEntry, exists := catalogs[kind]
			if !exists {
				rows, metadata, err := catalog.Load(ctx, kind, "", "", "")
				if err != nil {
					return nil, nil, 5, fmt.Errorf("A current public catalog could not be read; the batch was not submitted.")
				}
				catalogEntry = batchCatalog{rows, metadata}
				catalogs[kind] = catalogEntry
			}
			entry, err = prepareBatchItem(entry, catalogEntry)
			if err != nil {
				entry.reason = err.Error()
				if entry.code == 0 {
					entry.code = 3
				}
			}
		}
		if entry.estimated != "" {
			amount, err := batchpkg.Money(entry.estimated)
			if err != nil {
				entry.code = 5
				entry.reason = "The estimate amount is invalid."
			} else {
				estimated.Add(estimated, amount)
			}
		}
		if item.BudgetUSD != "" {
			limit, err := batchpkg.Money(item.BudgetUSD)
			if err != nil {
				entry.code = 2
				entry.reason = "An item budget is invalid."
			} else {
				allocated.Add(allocated, limit)
				if entry.code == 0 {
					amount, _ := batchpkg.Money(entry.estimated)
					if amount.Cmp(limit) > 0 {
						entry.code = 4
						entry.reason = "The current item estimate exceeds its explicit item budget."
					}
				}
			}
		}
		if entry.code != 0 {
			complete = false
			code = batchPriority(code, entry.code)
		}
		prepared = append(prepared, entry)
	}
	var total any
	if opts.BudgetUSD != "" {
		limit, err := batchpkg.Money(opts.BudgetUSD)
		if err != nil {
			return nil, nil, 2, err
		}
		total = decimalUSD(limit)
		if estimated.Cmp(limit) > 0 || allocated.Cmp(limit) > 0 {
			complete = false
			code = batchPriority(code, 4)
		}
	}
	totals := map[string]any{"estimated_usd": nil, "allocated_budget_usd": nil, "budget_usd": total, "complete": complete}
	capsKnown := true
	for _, entry := range prepared {
		if entry.item.BudgetUSD == "" {
			capsKnown = false
		}
	}
	if capsKnown {
		totals["allocated_budget_usd"] = decimalUSD(allocated)
	}
	if opts.BudgetUSD != "" {
		limit, _ := batchpkg.Money(opts.BudgetUSD)
		if allocated.Cmp(limit) > 0 {
			totals["reason"] = "The sum of allocated item budget caps exceeds the batch budget."
		} else if estimated.Cmp(limit) > 0 {
			totals["reason"] = "The current total estimate exceeds the batch budget."
		}
	}
	priced := true
	for _, entry := range prepared {
		if entry.estimated == "" {
			priced = false
		}
	}
	if priced {
		totals["estimated_usd"] = decimalUSD(estimated)
	}
	return prepared, totals, code, nil
}

func prepareBatchItem(entry batchPrepared, public batchCatalog) (batchPrepared, error) {
	item := entry.item
	if item.Kind != "video" {
		options := commands.ModalityOptions{Kind: item.Kind, Model: item.Model, Resolution: item.Resolution, Voice: item.Voice, Format: item.Format, MaxTokens: item.MaxTokens, InputTokens: item.InputTokens, RequireZDR: item.RequireZDR, RequireTEE: item.RequireTEE, BudgetUSD: item.BudgetUSD, Output: item.Output, Execute: true, AcceptPriceChange: true}
		inv := commands.Invocation{JSON: true, Modality: &options}
		plan, code, err := prepareModalityData(inv, entry.input, public.rows, public.metadata)
		if err != nil {
			entry.code = code
			return entry, err
		}
		if item.Kind == "image" && entry.input != "" {
			if err := image.ValidatePrompt(entry.input, *plan.imagePlan); err != nil {
				entry.code = 2
				return entry, fmt.Errorf("The private image input is invalid or exceeds this model's limit.")
			}
		}
		entry.invocation = inv
		entry.prepared = plan
		entry.code = code
		rows, _ := plan.payload["results"].([]map[string]any)
		if len(rows) != 1 {
			entry.code = 5
			return entry, fmt.Errorf("The item estimate is not unique.")
		}
		entry.estimated, _ = rows[0]["total_usd"].(string)
		finalizeBatchParameters(&entry)
		return entry, nil
	}
	request := video.Request{Model: item.Model, Resolution: item.Resolution, Duration: json.Number(strconv.Itoa(item.Seconds)), Input: "text"}
	if err := video.ValidateRequest(request); err != nil {
		entry.code = 2
		return entry, err
	}
	inv := commands.Invocation{JSON: true, Quote: &request, Options: commandsVideoOptions(item), Generate: &commands.GenerateOptions{Execute: true, AcceptPriceChange: true}}
	if entry.input != "" {
		if err := video.ValidateQueueRequest(video.QueueRequest{Model: item.Model, Resolution: item.Resolution, Duration: request.Duration, Prompt: entry.input}); err != nil {
			entry.code = 2
			return entry, fmt.Errorf("The private video input is invalid.")
		}
		if err := validateGenerationCatalogRows(inv, entry.input, public.rows); err != nil {
			entry.code = 3
			return entry, err
		}
	}
	options, reason := matchingQuoteOptions(inv, public.rows)
	if reason != "" {
		entry.code = 3
		return entry, fmt.Errorf("A unique reference-free video configuration is not established.")
	}
	payload, code, err := catalog.Evaluate(options, public.rows)
	if err != nil {
		entry.code = code
		return entry, fmt.Errorf("The video estimate could not be validated.")
	}
	results, _ := payload["results"].([]map[string]any)
	if len(results) != 1 || results[0]["status"] != "estimated" {
		entry.code = 3
		return entry, fmt.Errorf("An exact video duration price is unavailable.")
	}
	for key, value := range public.metadata {
		payload[key] = value
	}
	entry.invocation = inv
	entry.prepared = preparedModality{input: entry.input, payload: payload, expires: time.Now().Add(60 * time.Second)}
	entry.code = code
	entry.estimated, _ = results[0]["total_usd"].(string)
	finalizeBatchParameters(&entry)
	return entry, nil
}

func commandsVideoOptions(item batchpkg.Item) catalog.Options {
	return catalog.Options{Command: "price", Type: "video", IDs: []string{item.Model}, Seconds: []int{item.Seconds}, Resolution: item.Resolution, AspectRatio: "16:9", Audio: true, Clips: json.Number("1"), Requests: json.Number("1"), InputTokens: json.Number("0"), OutputTokens: json.Number("0"), BudgetUSD: item.BudgetUSD}
}

func batchPreviewPayload(kind, phase string, manifest batchpkg.Manifest, prepared []batchPrepared, totals map[string]any, code int) map[string]any {
	results := make([]map[string]any, 0, len(prepared))
	for _, entry := range prepared {
		state := "estimated"
		if entry.code != 0 {
			state = "blocked"
		}
		result := map[string]any{"id": entry.item.ID, "kind": entry.item.Kind, "model": entry.item.Model, "status": state, "estimated_usd": nil, "budget_usd": entry.item.BudgetUSD, "exit_code": entry.code}
		if entry.estimated != "" {
			result["estimated_usd"] = entry.estimated
		}
		if entry.reason != "" {
			result["reason"] = entry.reason
		}
		if conditions, ok := entry.prepared.payload["conditions"]; ok {
			result["conditions"] = conditions
		}
		results = append(results, result)
	}
	payload := map[string]any{"schema_version": 1, "kind": kind, "phase": phase, "complete": code == 0, "submitted": false, "credential_accessed": false, "request_attempted": false, "input_uploaded": false, "totals": totals, "results": results, "manifest": filepath.Base(manifest.Path), "note": "Local structured preflight and live public catalogs only. Inputs and keys are never printed. Prices may change; no client estimate is a server-enforced spending cap."}
	if totals["reason"] != nil {
		payload["reason"] = totals["reason"]
	}
	return payload
}

func batchStateName(operation string) string {
	if operation == "estimate" {
		return "batch_estimate"
	}
	return "batch_" + strings.TrimSpace(operation)
}

func batchPriority(current, candidate int) int {
	rank := map[int]int{0: 0, 4: 1, 3: 2, 2: 3, 5: 4}
	if rank[candidate] > rank[current] {
		return candidate
	}
	return current
}

func finalizeBatchParameters(entry *batchPrepared) {
	resolved := map[string]any{}
	if entry.prepared.speechPlan != nil {
		resolved["voice"] = entry.prepared.speechPlan.Voice
		resolved["format"] = entry.prepared.speechPlan.Format
	}
	if entry.prepared.imagePlan != nil {
		resolved["resolution"] = entry.prepared.imagePlan.Resolution
	}
	if entry.prepared.chatPlan != nil {
		resolved["max_tokens"] = entry.prepared.chatPlan.MaxTokens
		resolved["input_tokens"] = entry.prepared.chatPlan.InputTokens
	}
	if conditions, ok := entry.prepared.payload["conditions"].(map[string]any); ok && entry.item.Kind == "video" {
		resolved["aspect_ratio"] = conditions["aspect_ratio"]
		resolved["audio"] = conditions["audio"]
	}
	raw, _ := json.Marshal(struct {
		Item     batchpkg.Item
		Resolved map[string]any
	}{entry.item, resolved})
	entry.parameterDigest = batchpkg.InputDigest(string(raw))
}

func preflightBatchOutputs(prepared []batchPrepared, store *batchpkg.Store) error {
	for _, entry := range prepared {
		output := entry.item.Output
		if output == "" && entry.item.Kind == "chat" {
			output = filepath.Join(store.Dir(), entry.item.ID+".output.txt")
		}
		if output == "" {
			continue
		}
		if entry.item.Output != "" {
			relative, err := filepath.Rel(store.Dir(), output)
			if err != nil || relative == "." || relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return fmt.Errorf("Explicit outputs must not overlap the private checkpoint directory.")
			}
		}
		reservation, err := speech.PrepareOutput(output)
		if err != nil {
			return fmt.Errorf("A selected output cannot be safely created without replacement.")
		}
		if err := reservation.Close(); err != nil {
			return fmt.Errorf("A private output reservation could not be released safely.")
		}
	}
	return nil
}
