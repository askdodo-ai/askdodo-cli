package catalog

import (
	"errors"
	"fmt"
	"math/big"
	"unicode/utf8"

	"github.com/askdodo-ai/askdodo-cli/internal/image"
	"github.com/askdodo-ai/askdodo-cli/internal/speech"
)

// evaluateMediaPricing reuses the same exact-row pricing functions as the
// generation previews; it cannot obtain credentials or submit a paid request.
func evaluateMediaPricing(opts Options, rows []Object, conditions Object, budget *big.Rat) (Object, int, error) {
	if opts.Type == "audio" && opts.SpeechInput == "" {
		return nil, 2, fmt.Errorf("audio pricing requires one nonblank private text input")
	}
	conditions["requests"] = opts.Requests
	conditions["budget_usd"] = nil
	if budget != nil {
		conditions["budget_usd"] = usd(budget)
	}
	if opts.Type == "image" {
		copyInto(conditions, Object{"capability": "t2i", "input_kind": "text", "resolution": opts.Resolution, "outputs_per_request": 1, "references": "none", "extras": []string{}})
	} else {
		copyInto(conditions, Object{"capability": "tts", "input_kind": "text", "code_points": utf8.RuneCountInString(opts.SpeechInput), "voice": nil, "format": nil, "references": "none", "extras": []string{}})
		if opts.Voice != "" {
			conditions["voice"] = opts.Voice
		}
		if opts.Format != "" {
			conditions["format"] = opts.Format
		}
	}
	results := []Object{}
	for _, id := range uniqueStrings(opts.IDs) {
		matches := matching(rows, id)
		result := failure(id, "quote_required", "")
		if len(matches) == 0 {
			results = append(results, unknown(result, "Exact model ID is absent", "missing"))
			continue
		}
		var unit string
		if opts.Type == "image" {
			plan, err := image.Estimate(matches, image.Options{Model: id, Resolution: opts.Resolution})
			if err != nil {
				var problem *image.Error
				if errors.As(err, &problem) {
					if problem.Kind == "invalid_response" {
						return nil, 5, fmt.Errorf("invalid published image pricing metadata")
					}
					status := "quote_required"
					if problem.Kind == "invalid_request" {
						status = "unsupported"
					}
					results = append(results, unknown(result, problem.Error(), status))
					continue
				}
				return nil, 5, fmt.Errorf("image catalog could not be evaluated")
			}
			unit = plan.UnitUSD
			result["source_conditions"] = Object{"capability": "t2i", "input_kind": "text", "resolution": plan.Resolution, "outputs_per_request": 1, "references": "none", "extras": []string{}}
		} else {
			candidates := []Object{}
			for _, row := range matches {
				if row["capability"] == "tts" {
					candidates = append(candidates, row)
				}
			}
			if len(candidates) == 0 {
				results = append(results, unknown(result, "Only text-to-speech pricing is supported", "unsupported"))
				continue
			}
			plan, err := speech.Estimate(candidates, speech.Options{Model: id, Voice: opts.Voice, Format: opts.Format}, opts.SpeechInput)
			if err != nil {
				var problem *speech.Error
				if errors.As(err, &problem) {
					status := "quote_required"
					if problem.Kind == "invalid_request" {
						status = "unsupported"
					}
					results = append(results, unknown(result, problem.Error(), status))
					continue
				}
				return nil, 5, fmt.Errorf("audio catalog could not be evaluated")
			}
			unit = plan.UnitUSD
			result["voice"] = plan.Voice
			result["format"] = plan.Format
			result["code_points"] = plan.CodePoints
			result["billed_characters"] = plan.BilledCharacters
			result["source_conditions"] = Object{"capability": "tts", "voice": plan.Voice, "format": plan.Format, "code_points": plan.CodePoints, "billed_characters": plan.BilledCharacters, "references": "none"}
		}
		amount, ok := new(big.Rat).SetString(unit)
		if !ok || amount.Sign() < 0 {
			return nil, 5, fmt.Errorf("invalid media estimate amount")
		}
		results = append(results, priced(result, amount, opts.Requests, budget))
	}
	sortResults(results)
	complete, viable := true, false
	for _, item := range results {
		complete = complete && !unknownStatus(item["status"])
		viable = viable || (item["status"] == "estimated" && item["within_budget"] != false)
	}
	payload := Object{"kind": "catalog_estimate", "conditions": conditions, "complete": complete, "results": results, "note": "Independent API catalog estimates, one output per request, no references or extras. Image estimates use exact published default configurations. TTS counts Unicode code points; each request applies the model's minimum, step rounding and microUSD ceiling before multiplying requests. Model-default voices/formats may differ and are shown per candidate. No private text was uploaded, no credentials were read, and no job was submitted; estimates do not lock future charges."}
	code := 0
	if !complete {
		code = 3
	} else if !viable {
		code = 4
	}
	return payload, code, nil
}
