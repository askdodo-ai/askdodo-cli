package catalog

import (
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
)

func validate(opts Options, rows []Object) (int, error) {
	for _, row := range rows {
		id, ok := row["id"].(string)
		if !ok || id == "" {
			return 5, fmt.Errorf("catalog rows must be objects with nonempty string IDs")
		}
		if _, err := rowType(row); err != nil {
			return 5, err
		}
	}
	switch opts.Command {
	case "models", "show", "price", "compare", "privacy":
	default:
		return 2, fmt.Errorf("unsupported command")
	}
	switch opts.Type {
	case "text", "video", "image", "audio", "all":
	default:
		return 2, fmt.Errorf("unsupported model type")
	}
	if (opts.Command == "price" || opts.Command == "compare") && opts.Type == "all" {
		return 2, fmt.Errorf("pricing requires one model type")
	}
	if opts.Command != "models" && len(opts.IDs) == 0 {
		return 2, fmt.Errorf("at least one exact model ID is required")
	}
	if (opts.Command == "show" || opts.Command == "price" || opts.Command == "privacy") && len(opts.IDs) != 1 {
		return 2, fmt.Errorf("this command requires exactly one model ID")
	}
	for _, id := range opts.IDs {
		if id == "" {
			return 2, fmt.Errorf("model IDs must be nonempty strings")
		}
	}
	if opts.Type != "text" && (opts.RequireZDR || opts.RequireTEE) {
		return 2, fmt.Errorf("privacy requirements apply to text API routes only")
	}
	for _, field := range []struct {
		name     string
		value    any
		positive bool
	}{
		{"clips", opts.Clips, true}, {"requests", opts.Requests, true}, {"input_tokens", opts.InputTokens, false}, {"output_tokens", opts.OutputTokens, false},
	} {
		n, ok := integer(field.value)
		if !ok || n.Sign() < 0 || (field.positive && n.Sign() == 0) {
			kind := "nonnegative"
			if field.positive {
				kind = "positive"
			}
			return 2, fmt.Errorf("%s must be a %s integer", field.name, kind)
		}
		if n.Cmp(new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)) >= 0 {
			return 2, fmt.Errorf("%s exceeds supported workload size", field.name)
		}
	}
	if len(opts.Seconds) == 0 {
		return 2, fmt.Errorf("seconds must be positive integers")
	}
	for _, second := range opts.Seconds {
		if second <= 0 {
			return 2, fmt.Errorf("seconds must be positive integers")
		}
	}
	return 0, nil
}

// ValidateOptions checks arguments before any catalog network request.
func ValidateOptions(opts Options) error {
	if _, err := validate(opts, nil); err != nil {
		return err
	}
	if opts.BudgetUSD != "" {
		if _, err := decimal(opts.BudgetUSD); err != nil {
			return fmt.Errorf("invalid budget_usd: %w", err)
		}
	}
	return nil
}

// Evaluate returns a stable JSON payload and exit status without network or I/O.
// Errors are classified as invalid options (2) or malformed catalog data (5).
func Evaluate(opts Options, rows []map[string]any) (map[string]any, int, error) {
	if code, err := validate(opts, rows); err != nil {
		return nil, code, err
	}
	// Normalize integer JSON lexemes so direct callers also receive valid JSON.
	opts.Clips = json.Number(countValue(opts.Clips).String())
	opts.Requests = json.Number(countValue(opts.Requests).String())
	opts.InputTokens = json.Number(countValue(opts.InputTokens).String())
	opts.OutputTokens = json.Number(countValue(opts.OutputTokens).String())
	var budget *big.Rat
	if opts.BudgetUSD != "" {
		var err error
		budget, err = decimal(opts.BudgetUSD)
		if err != nil {
			return nil, 2, fmt.Errorf("invalid budget_usd: %w", err)
		}
	}
	selected := []Object{}
	for _, row := range rows {
		kind, _ := rowType(row)
		if opts.Type == "all" || kind == opts.Type {
			selected = append(selected, row)
		}
	}
	conditions := Object{"type": opts.Type, "require_zdr": opts.RequireZDR, "require_tee": opts.RequireTEE}
	if opts.Command == "models" || opts.Command == "show" || opts.Command == "privacy" {
		return evaluateInspection(opts, selected, conditions)
	}
	return evaluatePricing(opts, selected, conditions, budget)
}

func evaluateInspection(opts Options, selected []Object, conditions Object) (Object, int, error) {
	conditions["search"] = nil
	if opts.Search != "" {
		conditions["search"] = opts.Search
	}
	results, err := inspect(opts, selected)
	if err != nil {
		return nil, 5, err
	}
	filtered := opts.Command == "models" && (opts.RequireZDR || opts.RequireTEE)
	excluded, unknownCount := 0, 0
	for _, item := range results {
		if item["status"] == "excluded" {
			excluded++
		}
		if unknownStatus(item["status"]) {
			unknownCount++
		}
	}
	if filtered {
		keep := []Object{}
		for _, item := range results {
			if item["status"] == "available" {
				keep = append(keep, item)
			}
		}
		results = keep
	}
	kinds := map[string]string{"models": "model_catalog", "show": "model_details", "privacy": "privacy_claims"}
	complete := len(results) > 0 && unknownCount == 0
	if filtered {
		complete = unknownCount == 0
	}
	payload := Object{"kind": kinds[opts.Command], "conditions": conditions, "complete": complete, "results": results}
	if filtered {
		payload["excluded_count"] = excluded
		payload["unknown_count"] = unknownCount
	}
	if opts.Command == "privacy" {
		payload["note"] = privacyNote
	}
	code := 4
	if !complete {
		code = 3
	} else {
		for _, item := range results {
			if item["status"] == "available" || item["status"] == "eligible" {
				code = 0
				break
			}
		}
	}
	return payload, code, nil
}

func evaluatePricing(opts Options, selected []Object, conditions Object, budget *big.Rat) (Object, int, error) {
	if opts.Type == "image" || opts.Type == "audio" {
		return evaluateMediaPricing(opts, selected, conditions, budget)
	}
	conditions["budget_usd"] = nil
	if budget != nil {
		conditions["budget_usd"] = usd(budget)
	}
	seconds := uniqueInts(opts.Seconds)
	ids := uniqueStrings(opts.IDs)
	results := []Object{}
	if opts.Type == "video" {
		copyInto(conditions, Object{
			"capability": "t2v", "input_kind": "text", "resolution": opts.Resolution,
			"aspect_ratio": opts.AspectRatio, "audio": opts.Audio, "references": "none",
			"extras": []string{}, "seconds": seconds, "clips": opts.Clips,
		})
		if len(seconds) == 1 {
			conditions["seconds"] = seconds[0]
		}
		for _, duration := range seconds {
			group := []Object{}
			for _, id := range ids {
				item, err := video(id, matching(selected, id), opts, duration, budget)
				if err != nil {
					return nil, 5, err
				}
				group = append(group, item)
			}
			sortResults(group)
			results = append(results, group...)
		}
	} else {
		copyInto(conditions, Object{
			"input_tokens": opts.InputTokens, "output_tokens": opts.OutputTokens,
			"requests": opts.Requests, "cache": "uncached", "external_tools": "excluded",
		})
		for _, id := range ids {
			item, err := estimateText(id, matching(selected, id), opts, budget)
			if err != nil {
				return nil, 5, err
			}
			results = append(results, item)
		}
		sortResults(results)
	}
	complete := true
	for _, item := range results {
		complete = complete && !unknownStatus(item["status"])
	}
	payload := Object{"kind": "catalog_estimate", "conditions": conditions, "complete": complete, "results": results, "note": estimateNote}
	viable := true
	if opts.Type == "video" {
		for _, second := range seconds {
			found := false
			for _, item := range results {
				if item["seconds"] == second && item["status"] == "estimated" && item["within_budget"] != false {
					found = true
				}
			}
			viable = viable && found
		}
	} else {
		viable = false
		for _, item := range results {
			if item["status"] == "estimated" && item["within_budget"] != false {
				viable = true
			}
		}
	}
	code := 0
	if !complete {
		code = 3
	} else if !viable {
		code = 4
	}
	return payload, code, nil
}

func sortResults(results []Object) {
	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		estimatedA, estimatedB := a["status"] == "estimated", b["status"] == "estimated"
		if estimatedA != estimatedB {
			return estimatedA
		}
		if estimatedA {
			x, _ := new(big.Rat).SetString(text(a["total_usd"]))
			y, _ := new(big.Rat).SetString(text(b["total_usd"]))
			if order := x.Cmp(y); order != 0 {
				return order < 0
			}
		}
		return text(a["id"]) < text(b["id"])
	})
}
