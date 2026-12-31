package billing

import (
	"math/big"
	"time"
)

var aggregateFields = []string{
	"request_count", "accepted_count", "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens",
	"unknown_token_steps", "estimated_token_steps", "held_microusd", "charged_microusd", "refunded_microusd", "net_microusd",
}

func parseSummary(raw []byte, filter Filter) (map[string]any, error) {
	object, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	if object["timezone"] != "UTC" || !sameInstant(object["from"], filter.From) || !sameInstant(object["to"], filter.To) {
		return nil, invalidResponse()
	}
	result := map[string]any{"conditions": conditions(filter, false), "timezone": "UTC", "from": filter.From, "to": filter.To}
	result["observed_at"], err = timestamp(object["observed_at"])
	if err != nil {
		return nil, err
	}
	result["totals"], err = aggregate(object["totals"])
	if err != nil {
		return nil, err
	}
	for _, group := range []string{"daily", "monthly", "by_model"} {
		result[group], err = parseGroups(object[group], group, filter)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
func aggregate(raw any) (any, error) {
	if raw == nil {
		return nil, nil
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, invalidResponse()
	}
	result := map[string]any{}
	for _, field := range aggregateFields {
		value, err := integerText(object[field], field == "net_microusd", false)
		if err != nil {
			return nil, err
		}
		result[field] = value
	}
	if charged, refunded, net := bigint(result["charged_microusd"]), bigint(result["refunded_microusd"]), bigint(result["net_microusd"]); charged != nil && refunded != nil && net != nil {
		if new(big.Int).Sub(charged, refunded).Cmp(net) != 0 {
			return nil, invalidResponse()
		}
	}
	for _, kind := range []string{"held", "charged", "refunded", "net"} {
		result[kind+"_usd"] = microUSD(result[kind+"_microusd"])
	}
	return result, nil
}
func parseGroups(raw any, group string, filter Filter) (any, error) {
	if raw == nil {
		return nil, nil
	}
	values, ok := raw.([]any)
	if !ok {
		return nil, invalidResponse()
	}
	results := []map[string]any{}
	seen := map[string]bool{}
	for _, value := range values {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, invalidResponse()
		}
		safe, err := aggregate(object)
		if err != nil {
			return nil, err
		}
		result := safe.(map[string]any)
		key := ""
		if group == "by_model" {
			result["model"], err = model(object["model"])
			if err != nil {
				return nil, err
			}
			if filter.Model != "" && result["model"] != filter.Model {
				return nil, invalidResponse()
			}
			if name, ok := result["model"].(string); ok {
				key = name
			} else {
				key = "<unknown>"
			}
		} else {
			period, ok := object["period"].(string)
			if !ok {
				return nil, invalidResponse()
			}
			layout := "2006-01-02"
			if group == "monthly" {
				layout = "2006-01"
			}
			start, err := time.Parse(layout, period)
			if err != nil || start.Format(layout) != period {
				return nil, invalidResponse()
			}
			end := start.Add(24 * time.Hour)
			if group == "monthly" {
				end = start.AddDate(0, 1, 0)
			}
			lower, _ := time.Parse(time.RFC3339Nano, filter.From)
			upper, _ := time.Parse(time.RFC3339Nano, filter.To)
			if !start.Before(upper) || !end.After(lower) {
				return nil, invalidResponse()
			}
			result["period"] = period
			key = period
		}
		if seen[key] {
			return nil, invalidResponse()
		}
		seen[key] = true
		results = append(results, result)
	}
	return results, nil
}
