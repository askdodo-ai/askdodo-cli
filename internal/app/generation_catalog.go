package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
)

// Paid text generation requires a unique current reference-free configuration,
// an exact supported duration, and a declared per-model prompt limit. The free
// preview remains independent of catalog availability.
func validateGenerationCatalog(ctx context.Context, inv commands.Invocation, prompt string) error {
	rows, _, err := catalog.Load(ctx, "video", "", "", "")
	if err != nil {
		return fmt.Errorf("Current text-generation requirements could not be verified from the public catalog; no job was submitted.")
	}
	return validateGenerationCatalogRows(inv, prompt, rows)
}

func validateGenerationCatalogRows(inv commands.Invocation, prompt string, rows []map[string]any) error {
	options, reason := matchingQuoteOptions(inv, rows)
	if reason != "" {
		return fmt.Errorf("No unique current text-to-video configuration could be verified; no job was submitted.")
	}
	options.BudgetUSD = ""
	estimate, _, err := catalog.Evaluate(options, rows)
	if err != nil {
		return fmt.Errorf("Current reference-free generation conditions could not be verified; no job was submitted.")
	}
	results, ok := estimate["results"].([]map[string]any)
	if !ok || len(results) != 1 || results[0]["status"] != "estimated" {
		return fmt.Errorf("The exact duration and reference-free text configuration are not established; no job was submitted.")
	}
	for _, row := range rows {
		if row["id"] != inv.Quote.Model || row["capability"] != "t2v" || row["input_kind"] != "text" || row["resolution"] != inv.Quote.Resolution {
			continue
		}
		limits, ok := row["input_limits"].(map[string]any)
		if !ok {
			break
		}
		definition, ok := limits["prompt"].(map[string]any)
		if !ok {
			break
		}
		raw, ok := definition["max_length"].(json.Number)
		if !ok {
			break
		}
		ceiling, ok := new(big.Int).SetString(string(raw), 10)
		if !ok || ceiling.Sign() <= 0 {
			break
		}
		units := int64(0)
		for _, r := range prompt {
			units++
			if r > 0xffff {
				units++
			}
		}
		length := new(big.Int).SetInt64(units)
		if length.Cmp(ceiling) > 0 {
			return fmt.Errorf("The private prompt exceeds the selected model's declared character limit; its content was not displayed.")
		}
		return nil
	}
	return fmt.Errorf("The selected model's prompt limit is not declared unambiguously; no job was submitted.")
}
