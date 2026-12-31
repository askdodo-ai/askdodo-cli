// Package chat prepares public-catalog estimates and executes one explicit text request.
package chat

import (
	"encoding/json"
	"math/big"
	"unicode/utf8"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
)

type Options struct {
	Model                  string
	MaxTokens              int
	InputTokens            json.Number
	RequireZDR, RequireTEE bool
}

type Plan struct {
	Model, UnitUSD, TotalUSD, Credits, InputTokenMethod string
	InputTokens                                         json.Number
	MaxTokens                                           int
	ZeroDataRetention, TEE                              any
}

// Prepare never reads credentials or calls inference. Prompt content stays local.
// The local byte heuristic covers user input and a fixed message allowance only.
// Gateway/model-added input is not included and can increase reported usage.
func Prepare(rows []map[string]any, opts Options, prompt string) (Plan, error) {
	if opts.Model == "" || opts.MaxTokens <= 0 || opts.MaxTokens > 1000000 {
		return Plan{}, problem("invalid_request", "invalid_parameters")
	}
	if prompt != "" && (!utf8.ValidString(prompt) || len(prompt) > 1024*1024) {
		return Plan{}, problem("invalid_request", "invalid_input")
	}
	matches := []map[string]any{}
	for _, row := range rows {
		if row["id"] == opts.Model {
			matches = append(matches, row)
		}
	}
	if len(matches) != 1 {
		return Plan{}, problem("catalog_unknown", "model_missing_or_ambiguous")
	}
	spec, ok := matches[0]["dodo"].(map[string]any)
	if !ok {
		return Plan{}, problem("catalog_unknown", "invalid_metadata")
	}
	protocols, ok := spec["protocols"].([]any)
	if !ok {
		return Plan{}, problem("catalog_unknown", "protocol_not_declared")
	}
	supported := false
	for _, protocol := range protocols {
		if protocol == "chat_completions" {
			supported = true
		}
	}
	if !supported {
		return Plan{}, problem("catalog_unknown", "chat_protocol_not_supported")
	}
	count := new(big.Int)
	method := "explicit local user-input estimate; additional gateway/model input is not included"
	if opts.InputTokens != "" {
		if _, ok := count.SetString(string(opts.InputTokens), 10); !ok || count.Sign() < 0 {
			return Plan{}, problem("invalid_request", "invalid_input_allowance")
		}
	}
	if prompt != "" {
		bound := new(big.Int).SetInt64(int64(len([]byte(prompt)) + 32))
		if bound.Cmp(count) > 0 {
			count = bound
		}
		method = "local user-input estimate: UTF-8 bytes plus 32 message tokens; not exact tokenization or total input usage"
		if opts.InputTokens != "" {
			method = "maximum of explicit local estimate and UTF-8 bytes plus 32 message tokens; additional gateway/model input is not included"
		}
	}
	if count.Sign() == 0 {
		return Plan{}, problem("invalid_request", "input_required")
	}
	arguments := catalog.Options{
		Command: "price", Type: "text", IDs: []string{opts.Model},
		RequireZDR: opts.RequireZDR, RequireTEE: opts.RequireTEE,
		InputTokens: json.Number(count.String()), OutputTokens: json.Number(big.NewInt(int64(opts.MaxTokens)).String()),
		Requests: json.Number("1"), Clips: json.Number("1"), Seconds: []int{5}, Audio: true,
	}
	payload, code, err := catalog.Evaluate(arguments, rows)
	if err != nil {
		if code == 2 {
			return Plan{}, problem("invalid_request", "invalid_allowance")
		}
		return Plan{}, problem("catalog_unknown", "invalid_catalog")
	}
	results, ok := payload["results"].([]map[string]any)
	if !ok || len(results) != 1 {
		return Plan{}, problem("catalog_unknown", "estimate_unavailable")
	}
	row := results[0]
	if row["status"] == "excluded" {
		return Plan{}, problem("policy", "privacy_requirement_not_met")
	}
	if row["status"] != "estimated" {
		return Plan{}, problem("catalog_unknown", "estimate_unavailable")
	}
	unit, ok := row["unit_usd"].(string)
	if !ok {
		return Plan{}, problem("catalog_unknown", "estimate_unavailable")
	}
	total, ok := row["total_usd"].(string)
	if !ok {
		return Plan{}, problem("catalog_unknown", "estimate_unavailable")
	}
	credits, ok := row["credits"].(string)
	if !ok {
		return Plan{}, problem("catalog_unknown", "estimate_unavailable")
	}
	return Plan{Model: opts.Model, UnitUSD: unit, TotalUSD: total, Credits: credits, InputTokens: json.Number(count.String()), MaxTokens: opts.MaxTokens, InputTokenMethod: method, ZeroDataRetention: spec["zero_data_retention"], TEE: spec["tee"]}, nil
}
