package catalog

import (
	"fmt"
	"math/big"
)

func estimateText(id string, rows []Object, opts Options, budget *big.Rat) (Object, error) {
	item := failure(id, "quote_required", "")
	if len(rows) != 1 {
		status := "ambiguous"
		if len(rows) == 0 {
			status = "missing"
		}
		return unknown(item, "Exact text route is absent or ambiguous", status), nil
	}
	row := rows[0]
	claims, err := privacy(row, opts)
	if err != nil {
		return nil, err
	}
	copyInto(item, claims)
	if claims["status"] != "eligible" {
		return item, nil
	}
	spec, _ := object(row["dodo"])
	for _, capacity := range []struct {
		field string
		need  *big.Int
	}{{"context_window", needTokens(opts)}, {"max_output_tokens", countValue(opts.OutputTokens)}} {
		raw := spec[capacity.field]
		if raw == nil {
			return unknown(item, "Missing capacity declaration: "+capacity.field), nil
		}
		ceiling, ok := integer(raw)
		if !ok || ceiling.Sign() < 0 {
			return nil, fmt.Errorf("invalid text capacity: %s", capacity.field)
		}
		if capacity.need.Cmp(ceiling) > 0 {
			return unknown(item, "Requested workload exceeds "+capacity.field, "unsupported"), nil
		}
	}
	pricing, ok := object(spec["price"])
	if !ok || pricing["unit"] != "microUSD/1M_tokens" {
		return unknown(item, "Missing or unsupported text price unit"), nil
	}
	_, offpeak := pricing["offpeak"]
	_, peak := pricing["peak_hours"]
	if offpeak || peak {
		return unknown(item, "Time-dependent rate requires matching conditions"), nil
	}
	if raw, exists := pricing["long_context"]; exists {
		tier, _ := object(raw)
		threshold, valid := integer(tier["threshold_tokens"])
		if !valid || threshold.Sign() <= 0 || needTokens(opts).Cmp(threshold) >= 0 {
			return unknown(item, "Possible long-context price tier requires matching conditions"), nil
		}
	}
	if pricing["input"] == nil || pricing["output"] == nil {
		return unknown(item, "Missing input/output token price"), nil
	}
	inp, err := money(pricing["input"])
	if err != nil {
		return nil, err
	}
	out, err := money(pricing["output"])
	if err != nil {
		return nil, err
	}
	item["input_usd_per_million_tokens"] = usd(divide(inp, 1000000))
	item["output_usd_per_million_tokens"] = usd(divide(out, 1000000))
	for _, field := range []string{"price_version", "effective_at"} {
		item[field] = pricing[field]
	}
	for _, field := range []string{"catalog_revision", "context_window", "max_output_tokens"} {
		item[field] = spec[field]
	}
	unit := divide(new(big.Rat).Add(mulCount(inp, opts.InputTokens), mulCount(out, opts.OutputTokens)), 1000000000000)
	return priced(item, unit, opts.Requests, budget), nil
}
