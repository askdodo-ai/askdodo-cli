package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/video"
)

func executeQuote(ctx context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	credential, err := config.LoadCredential(inv.APIKeyFile)
	if err != nil {
		return 2, &commandError{2, err.Error(), "Choose ASKDODO_API_KEY or one private --api-key-file; do not put a key in command arguments."}
	}
	quoted, err := video.NewClient().Quote(ctx, credential.Secret(), *inv.Quote)
	if err != nil {
		return quoteFailure(err)
	}
	payload, code, err := quotePayload(inv, quoted, credential.Source)
	if err != nil {
		return 5, &commandError{5, "The quote service returned an invalid monetary amount.", "Retry the quote; no generation was submitted."}
	}
	payload["comparison"] = compareCatalog(ctx, inv, quoted)
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "Cannot write command output", err.Error()}
	}
	return code, nil
}

func quoteFailure(err error) (int, error) {
	var quoteErr *video.Error
	if !errors.As(err, &quoteErr) {
		return 5, &commandError{5, "The authorized quote request could not be completed.", "Retry the free quote; no generation was submitted."}
	}
	code := 5
	hint := "Retry the free quote; no generation was submitted."
	switch quoteErr.Kind {
	case "invalid_request":
		code = 2
		hint = "Check the model, duration, resolution, and text input mode."
	case "authentication", "permission":
		hint = "Check the selected AskDodo API key and account API access."
	case "not_found":
		code = 3
		hint = "Check the current catalog for the exact model and specification."
	case "rate_limit":
		if quoteErr.RetryAfterSeconds > 0 {
			hint = fmt.Sprintf("Retry after %d seconds; the command does not retry automatically.", quoteErr.RetryAfterSeconds)
		}
	}
	return code, &commandError{code, quoteErr.Error(), hint}
}

func quotePayload(inv commands.Invocation, quote video.Response, credentialSource string) (map[string]any, int, error) {
	amount, ok := new(big.Rat).SetString(quote.QuoteUSD)
	if !ok || amount.Sign() < 0 {
		return nil, 5, fmt.Errorf("invalid quote amount")
	}
	result := map[string]any{
		"id":            inv.Quote.Model,
		"status":        "quoted",
		"unit_usd":      quote.QuoteUSD,
		"total_usd":     quote.QuoteUSD,
		"credits":       quote.Credits,
		"within_budget": nil,
		"reasons":       []string{},
	}
	var budgetValue any
	code := 0
	if inv.Options.BudgetUSD != "" {
		budget, ok := new(big.Rat).SetString(inv.Options.BudgetUSD)
		if !ok {
			return nil, 5, fmt.Errorf("invalid validated budget")
		}
		budgetValue = decimalUSD(budget)
		within := amount.Cmp(budget) <= 0
		result["within_budget"] = within
		result["budget_remaining_usd"] = decimalUSD(new(big.Rat).Sub(budget, amount))
		if !within {
			code = 4
		}
	}
	payload := map[string]any{
		"schema_version": 1,
		"kind":           "video_quote",
		"source":         video.Endpoint,
		"fetched_at":     quote.FetchedAt,
		"conditions": map[string]any{
			"model":            inv.Quote.Model,
			"duration_seconds": inv.Quote.Duration,
			"resolution":       inv.Quote.Resolution,
			"input":            inv.Quote.Input,
			"references":       "none",
			"clips":            1,
			"budget_usd":       budgetValue,
		},
		"complete":          true,
		"submitted":         false,
		"price_locked":      false,
		"credential_source": credentialSource,
		"results":           []map[string]any{result},
		"note":              "Free authorized API quote for one output; no generation was submitted. This quote does not lock a future price or guarantee a final charge. Studio prices may differ.",
	}
	return payload, code, nil
}

// compareCatalog never converts missing information into a zero difference.
// A catalog error cannot discard a valid authorized quote or trigger a retry.
func compareCatalog(ctx context.Context, inv commands.Invocation, quote video.Response) map[string]any {
	comparison := map[string]any{
		"status":                       "not_comparable",
		"catalog_default_estimate_usd": nil,
		"quote_minus_catalog_usd":      nil,
		"amounts_differ":               nil,
		"source":                       "https://gateway.askdodo.com/v1/api-models?type=video",
		"fetched_at":                   nil,
	}
	rows, metadata, err := catalog.Load(ctx, "video", "", "", "")
	if err != nil {
		comparison["reason"] = "The current public catalog could not be read; the authorized quote is still available."
		return comparison
	}
	comparison["source"] = metadata["source"]
	comparison["fetched_at"] = metadata["fetched_at"]
	opts, reason := matchingQuoteOptions(inv, rows)
	if reason != "" {
		comparison["reason"] = reason
		return comparison
	}
	estimate, _, err := catalog.Evaluate(opts, rows)
	if err != nil {
		comparison["reason"] = "The catalog configuration could not be interpreted safely."
		return comparison
	}
	results, ok := estimate["results"].([]map[string]any)
	if !ok || len(results) != 1 || results[0]["status"] != "estimated" {
		comparison["reason"] = "No unique exact catalog estimate matches the quote conditions."
		return comparison
	}
	published, ok := results[0]["unit_usd"].(string)
	if !ok {
		comparison["reason"] = "The catalog estimate has no validated USD amount."
		return comparison
	}
	catalogAmount, ok := new(big.Rat).SetString(published)
	if !ok {
		comparison["reason"] = "The catalog estimate has no validated USD amount."
		return comparison
	}
	quoteAmount, ok := new(big.Rat).SetString(quote.QuoteUSD)
	if !ok {
		comparison["reason"] = "The quote has no validated USD amount."
		return comparison
	}
	delta := new(big.Rat).Sub(quoteAmount, catalogAmount)
	comparison["catalog_default_estimate_usd"] = published
	comparison["diagnostic_quote_minus_default_usd"] = decimalUSD(delta)
	comparison["catalog_default_conditions"] = estimate["conditions"]
	comparison["amounts_differ"] = delta.Sign() != 0
	comparison["reason"] = "The quote response does not identify the selected channel or defaults. The catalog default estimate is informational; equivalent conditions are not established."
	if delta.Sign() != 0 {
		comparison["warning"] = "The displayed amounts differ. Review the selected model and conditions before relying on the quote; no job was submitted."
	} else {
		comparison["warning"] = "Equal displayed amounts do not prove equivalent conditions or lock a future price."
	}
	return comparison
}

// This CLI's minimal quote request sends no aspect-ratio or audio overrides.
// Only a unique
// default text configuration with explicit reference-free eligibility is shown
// independently. Its selected channel/defaults are not attested by the quote.
func matchingQuoteOptions(inv commands.Invocation, rows []map[string]any) (catalog.Options, string) {
	opts := inv.Options
	opts.BudgetUSD = ""
	matches := []map[string]any{}
	for _, row := range rows {
		if row["id"] == inv.Quote.Model && row["capability"] == "t2v" && row["input_kind"] == "text" && row["resolution"] == inv.Quote.Resolution {
			matches = append(matches, row)
		}
	}
	if len(matches) != 1 {
		return opts, "The current catalog has no unique text-to-video configuration for this model and resolution."
	}
	parameters, ok := matches[0]["parameters"].(map[string]any)
	if !ok {
		return opts, "The catalog does not declare the matching default parameter conditions."
	}
	aspect, ok := parameters["aspect_ratio"].(map[string]any)
	if !ok {
		return opts, "The catalog does not declare the matching default aspect ratio."
	}
	ratio, ok := aspect["default"].(string)
	if !ok {
		return opts, "The catalog does not declare the matching default aspect ratio."
	}
	audio, ok := parameters["audio"].(map[string]any)
	if !ok {
		return opts, "The catalog does not declare the matching default audio condition."
	}
	sound, ok := audio["default"].(bool)
	if !ok {
		return opts, "The catalog does not declare the matching default audio condition."
	}
	opts.AspectRatio = ratio
	opts.Audio = sound
	opts.Clips = json.Number("1")
	return opts, ""
}

func decimalUSD(value *big.Rat) string {
	denominator := new(big.Int).Set(value.Denom())
	two, five := 0, 0
	for denominator.Bit(0) == 0 {
		denominator.Rsh(denominator, 1)
		two++
	}
	factor := big.NewInt(5)
	for new(big.Int).Mod(denominator, factor).Sign() == 0 {
		denominator.Quo(denominator, factor)
		five++
	}
	places := max(two, five, 2)
	text := value.FloatString(places)
	if strings.Contains(text, ".") {
		for len(text)-strings.IndexByte(text, '.')-1 > 2 && strings.HasSuffix(text, "0") {
			text = strings.TrimSuffix(text, "0")
		}
	}
	return text
}
