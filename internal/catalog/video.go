package catalog

import (
	"fmt"
	"math/big"
)

// video estimates only one unique default-parameter text-to-video duration tier.
func video(id string, rows []Object, opts Options, seconds int, budget *big.Rat) (Object, error) {
	item := failure(id, "quote_required", "")
	item["seconds"] = seconds
	if len(rows) == 0 {
		return unknown(item, "Exact model ID is absent", "missing"), nil
	}
	candidates := []Object{}
	for _, r := range rows {
		if r["capability"] == "t2v" && r["input_kind"] == "text" && r["resolution"] == opts.Resolution {
			candidates = append(candidates, r)
		}
	}
	if len(candidates) != 1 {
		status := "quote_required"
		if len(candidates) > 1 {
			status = "ambiguous"
		}
		return unknown(item, "No unique exact ID+t2v+text+resolution configuration", status), nil
	}
	row := candidates[0]
	parameters, ok := object(row["parameters"])
	if !ok {
		return unknown(item, "Missing parameter declarations"), nil
	}
	for _, setting := range []struct {
		key      string
		expected any
	}{{"aspect_ratio", opts.AspectRatio}, {"audio", opts.Audio}} {
		parameter, ok := object(parameters[setting.key])
		if !ok {
			return unknown(item, "Missing supported values: "+setting.key), nil
		}
		values, ok := array(parameter["values"])
		if !ok {
			return unknown(item, "Missing supported values: "+setting.key), nil
		}
		supported := false
		for _, v := range values {
			valid := false
			if setting.key == "audio" {
				_, valid = v.(bool)
			} else {
				_, valid = v.(string)
			}
			if !valid {
				return nil, fmt.Errorf("invalid supported parameter values: %s", setting.key)
			}
			supported = supported || same(v, setting.expected)
		}
		if !supported {
			return unknown(item, "Explicitly unsupported parameter: "+setting.key, "unsupported"), nil
		}
		if !same(parameter["default"], setting.expected) {
			return unknown(item, "Requested "+setting.key+" is not the published default; matching price is not established"), nil
		}
	}
	limits, ok := object(row["input_limits"])
	if !ok {
		return unknown(item, "Missing input limits; no-reference eligibility unknown"), nil
	}
	for _, key := range []string{"reference_image", "reference_audio", "reference_video"} {
		limit, ok := object(limits[key])
		if ok {
			count, countOK := integer(limit["min_count"])
			if same(limit["required"], true) || limit["mode"] == "required" || (countOK && count.Sign() > 0) {
				return unknown(item, "Required non-text input: "+key, "unsupported"), nil
			}
		}
		if !ok || !same(limit["required"], false) {
			return unknown(item, "Reference input is not explicitly optional: "+key), nil
		}
	}
	// Sort map keys because contradictory declarations must have deterministic reasons.
	for _, key := range sortedKeys(limits) {
		limit, ok := object(limits[key])
		if key == "prompt" || !ok {
			continue
		}
		count := big.NewInt(0)
		if raw, exists := limit["min_count"]; exists {
			var valid bool
			count, valid = integer(raw)
			if !valid || count.Sign() < 0 {
				return nil, fmt.Errorf("invalid input min_count: %s", key)
			}
		}
		if same(limit["required"], true) || limit["mode"] == "required" || count.Sign() > 0 {
			return unknown(item, "Required non-text input: "+key, "unsupported"), nil
		}
	}
	pricing, ok := object(row["pricing"])
	if !ok || pricing["unit"] != "microUSD/video" || pricing["billing"] != "per_video_duration_tier" {
		return unknown(item, "Missing or unsupported billing unit/method"), nil
	}
	durations, ok := array(row["durations"])
	if !ok {
		return unknown(item, "Missing exact duration tiers; interpolation is disabled"), nil
	}
	tiers := []Object{}
	for _, raw := range durations {
		tier, ok := object(raw)
		if !ok {
			return nil, fmt.Errorf("invalid duration tiers")
		}
		duration, ok := integer(tier["duration_seconds"])
		if !ok || duration.Sign() <= 0 {
			return nil, fmt.Errorf("invalid duration tiers")
		}
		if duration.Cmp(big.NewInt(int64(seconds))) == 0 {
			tiers = append(tiers, tier)
		}
	}
	if len(tiers) != 1 || tiers[0]["price_microusd"] == nil {
		return unknown(item, "No unique exact published duration price; interpolation is disabled"), nil
	}
	raw, err := money(tiers[0]["price_microusd"])
	if err != nil {
		return nil, err
	}
	if !raw.IsInt() {
		return nil, fmt.Errorf("video microUSD must be a whole number")
	}
	unit := divide(raw, 1000000)
	if tiers[0]["price_credits"] != nil {
		credits, err := money(tiers[0]["price_credits"])
		if err != nil {
			return nil, err
		}
		if credits.Cmp(mulInt(unit, 100)) != 0 {
			return nil, fmt.Errorf("published video USD and credits disagree")
		}
	}
	item["source_conditions"] = Object{
		"capability": "t2v", "input_kind": "text", "resolution": opts.Resolution,
		"aspect_ratio": opts.AspectRatio, "audio": opts.Audio, "references": "none",
		"extras": []string{}, "price_microusd": number(raw),
		"billing": pricing["billing"], "price_unit": pricing["unit"],
	}
	return priced(item, unit, opts.Clips, budget), nil
}
