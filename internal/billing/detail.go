package billing

import (
	"encoding/json"
	"math/big"
	"time"
)

func parseShow(raw []byte, expected string) (map[string]any, error) {
	object, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	result, err := requestInfo(object)
	if err != nil {
		return nil, err
	}
	if result["request_id"] != expected {
		return nil, invalidResponse()
	}
	result["billing_status"], err = enumeration(object["billing_status"], "NOT_STARTED", "PENDING", "SETTLED")
	if err != nil {
		return nil, err
	}
	for _, field := range []string{"operation", "capability"} {
		result[field], err = enumeration(object[field], "t2i", "i2i", "t2v", "i2v", "v2v", "t2a", "tts", "stt", "voice_design")
		if err != nil {
			return nil, err
		}
	}
	result["usage"], err = parseUsage(object["usage"])
	if err != nil {
		return nil, err
	}
	result["media"], err = parseMedia(object["media"])
	if err != nil {
		return nil, err
	}
	steps, held, err := parseSteps(object["steps"])
	if err != nil {
		return nil, err
	}
	result["steps"] = steps
	ledger, totals, err := parseLedger(object["ledger"])
	if err != nil {
		return nil, err
	}
	result["ledger"] = ledger
	totals["held_microusd"] = held
	totals["held_usd"] = microUSD(held)
	settled := result["billing_status"] == "SETTLED"
	totals["final_net_usd"] = nil
	if settled && totals["amounts_known"] == true {
		totals["final_net_usd"] = totals["net_usd"]
	}
	return map[string]any{"result": result, "billing_status": result["billing_status"], "settled": settled, "totals": totals}, nil
}
func parseUsage(raw any) (any, error) {
	if raw == nil {
		return nil, nil
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, invalidResponse()
	}
	result := map[string]any{}
	var err error
	result["unit"], err = enumeration(object["unit"], "images", "seconds", "chars", "voices", "tokens")
	if err != nil {
		return nil, err
	}
	result["quantity"], err = integerText(object["quantity"], false, true)
	if err != nil {
		return nil, err
	}
	result["resolution"], err = resolution(object["resolution"])
	if err != nil {
		return nil, err
	}
	return result, nil
}
func resolution(raw any) (any, error) {
	if raw == nil {
		return nil, nil
	}
	value, ok := raw.(string)
	if !ok || len(value) > 64 {
		return nil, invalidResponse()
	}
	for _, char := range value {
		if !(char >= '0' && char <= '9' || char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || char == '.' || char == '_' || char == '-') {
			return nil, invalidResponse()
		}
	}
	if value == "" {
		return nil, invalidResponse()
	}
	return value, nil
}
func parseMedia(raw any) (any, error) {
	if raw == nil {
		return nil, nil
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, invalidResponse()
	}
	result := map[string]any{}
	var err error
	result["job_status"], err = enumeration(object["job_status"], "PROCESSING", "COMPLETED", "REFUND_PENDING", "REFUNDED")
	if err != nil {
		return nil, err
	}
	result["error_code"], err = enumeration(object["error_code"], "content_policy_violation", "unsupported_media", "upstream_busy", "generation_timeout", "upstream_error")
	if err != nil {
		return nil, err
	}
	result["price_microusd"], err = integerText(object["price_microusd"], false, false)
	if err != nil {
		return nil, err
	}
	result["price_usd"] = microUSD(result["price_microusd"])
	return result, nil
}
func parseSteps(raw any) (any, any, error) {
	if raw == nil {
		return nil, nil, nil
	}
	values, ok := raw.([]any)
	if !ok {
		return nil, nil, invalidResponse()
	}
	results := []map[string]any{}
	seen := map[string]bool{}
	held := new(big.Int)
	heldKnown := true
	for _, value := range values {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, nil, invalidResponse()
		}
		result, err := parseStep(object)
		if err != nil {
			return nil, nil, err
		}
		if sequence, ok := result["sequence"].(string); ok {
			if seen[sequence] {
				return nil, nil, invalidResponse()
			}
			seen[sequence] = true
		}
		status := result["status"]
		if status == nil {
			heldKnown = false
		} else if status == "RESERVED" || status == "PENDING_CHARGE" {
			amount := bigint(result["held_microusd"])
			if amount == nil {
				heldKnown = false
			} else {
				held.Add(held, amount)
			}
		} else if amount := bigint(result["held_microusd"]); amount != nil && amount.Sign() != 0 {
			return nil, nil, invalidResponse()
		}
		results = append(results, result)
	}
	if !heldKnown {
		return results, nil, nil
	}
	return results, held.String(), nil
}
func parseStep(object map[string]any) (map[string]any, error) {
	result := map[string]any{}
	var err error
	result["sequence"], err = integerText(object["sequence"], false, true)
	if err != nil {
		return nil, err
	}
	result["kind"], err = enumeration(object["kind"], "MODEL", "TOOL", "UNIT")
	if err != nil {
		return nil, err
	}
	result["status"], err = enumeration(object["status"], "RESERVED", "PENDING_CHARGE", "CHARGED", "NO_CHARGE")
	if err != nil {
		return nil, err
	}
	result["price_tier"], err = enumeration(object["price_tier"], "peak", "offpeak")
	if err != nil {
		return nil, err
	}
	result["tokens"] = nil
	if raw := object["tokens"]; raw != nil {
		source, ok := raw.(map[string]any)
		if !ok {
			return nil, invalidResponse()
		}
		tokens := map[string]any{}
		tokens["source"], err = enumeration(source["source"], "ACTUAL", "ESTIMATED", "UNKNOWN")
		if err != nil {
			return nil, err
		}
		for _, field := range []string{"input", "output", "cache_read", "cache_write"} {
			tokens[field], err = integerText(source[field], false, true)
			if err != nil {
				return nil, err
			}
		}
		result["tokens"] = tokens
	}
	for _, field := range []string{"reservation_microusd", "held_microusd", "released_microusd", "calculated_charge_microusd"} {
		result[field], err = integerText(object[field], false, false)
		if err != nil {
			return nil, err
		}
	}
	for _, field := range []string{"created_at", "settled_at"} {
		result[field], err = timestamp(object[field])
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func parseLedger(raw any) (any, map[string]any, error) {
	totals := map[string]any{
		"charged_microusd": nil, "refunded_microusd": nil, "net_microusd": nil,
		"charged_usd": nil, "refunded_usd": nil, "net_usd": nil,
		"ledger_complete": false, "amounts_known": false, "ledger_entry_count": nil,
		"has_ledger_entries": nil, "duplicates_removed": 0,
	}
	if raw == nil {
		return nil, totals, nil
	}
	values, ok := raw.([]any)
	if !ok {
		return nil, nil, invalidResponse()
	}
	results := []map[string]any{}
	seen := map[string]string{}
	charged, refunded := new(big.Int), new(big.Int)
	complete := true
	duplicates := 0
	for _, value := range values {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, nil, invalidResponse()
		}
		safe, err := ledgerEntry(object)
		if err != nil {
			return nil, nil, err
		}
		id := safe["entry_id"].(string)
		encoded, _ := json.Marshal(safe)
		if previous, exists := seen[id]; exists {
			if previous != string(encoded) {
				return nil, nil, invalidResponse()
			}
			duplicates++
			continue
		}
		seen[id] = string(encoded)
		amount := bigint(safe["amount_microusd"])
		if amount == nil || safe["kind"] == nil || safe["direction"] == nil {
			complete = false
		} else if safe["kind"] == "CHARGE" && safe["direction"] == "DEBIT" {
			charged.Add(charged, amount)
		} else if safe["kind"] == "REFUND" && safe["direction"] == "CREDIT" {
			refunded.Add(refunded, amount)
		} else {
			return nil, nil, invalidResponse()
		}
		results = append(results, safe)
	}
	totals["ledger_entry_count"] = len(results)
	totals["has_ledger_entries"] = len(results) > 0
	totals["duplicates_removed"] = duplicates
	totals["ledger_complete"] = complete
	totals["amounts_known"] = complete && len(results) > 0
	if complete && len(results) > 0 {
		totals["charged_microusd"] = charged.String()
		totals["refunded_microusd"] = refunded.String()
		totals["net_microusd"] = new(big.Int).Sub(charged, refunded).String()
		for _, kind := range []string{"charged", "refunded", "net"} {
			totals[kind+"_usd"] = microUSD(totals[kind+"_microusd"])
		}
	}
	return results, totals, nil
}
func ledgerEntry(object map[string]any) (map[string]any, error) {
	result := map[string]any{}
	var err error
	result["entry_id"], err = integerText(object["entry_id"], false, false)
	if err != nil {
		return nil, err
	}
	if id := bigint(result["entry_id"]); id == nil || id.Sign() <= 0 {
		return nil, invalidResponse()
	}
	result["kind"], err = enumeration(object["kind"], "CHARGE", "REFUND")
	if err != nil {
		return nil, err
	}
	result["direction"], err = enumeration(object["direction"], "DEBIT", "CREDIT")
	if err != nil {
		return nil, err
	}
	result["amount_microusd"], err = integerText(object["amount_microusd"], false, false)
	if err != nil {
		return nil, err
	}
	result["refund_of"], err = integerText(object["refund_of"], false, false)
	if err != nil {
		return nil, err
	}
	if id := bigint(result["refund_of"]); id != nil && id.Sign() <= 0 {
		return nil, invalidResponse()
	}
	result["step_sequence"], err = integerText(object["step_sequence"], false, true)
	if err != nil {
		return nil, err
	}
	result["created_at"], err = timestamp(object["created_at"])
	if err != nil {
		return nil, err
	}
	return result, nil
}

// The API's timestamps remain UTC strings; this helper is used for stable equality.
func sameInstant(raw any, expected string) bool {
	value, ok := raw.(string)
	if !ok {
		return false
	}
	a, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return false
	}
	b, err := time.Parse(time.RFC3339Nano, expected)
	return err == nil && a.Equal(b)
}
