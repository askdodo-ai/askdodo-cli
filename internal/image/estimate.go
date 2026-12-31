package image

import (
	"encoding/json"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

var decimalPattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?(?:[eE]([+-]?[0-9]+))?$`)

// Estimate adapts AskDodo Skills image_cost.py's exact-row/count/unit checks.
// It never obtains credentials or sends a generation request.
func Estimate(rows []map[string]any, opts Options) (Plan, error) {
	if err := ValidateOptions(opts); err != nil {
		return Plan{}, err
	}
	matches := []map[string]any{}
	for _, row := range rows {
		if row["id"] == opts.Model && row["capability"] == "t2i" && row["size"] == opts.Resolution {
			matches = append(matches, row)
		}
	}
	if len(matches) != 1 {
		return Plan{}, unpriced("exact_configuration_required")
	}
	row := matches[0]
	if row["input_kind"] != "text" {
		return Plan{}, unpriced("text_input_required")
	}
	if count, ok := integer(row["output_count"]); !ok || count.Cmp(big.NewInt(1)) != 0 {
		return Plan{}, unpriced("single_output_required")
	}
	if count, ok := integer(row["input_image_count"]); !ok || count.Sign() != 0 {
		return Plan{}, unpriced("no_reference_configuration_required")
	}
	if raw, exists := row["min_input_images"]; exists {
		count, ok := integer(raw)
		if !ok || count.Sign() != 0 {
			return Plan{}, unpriced("no_reference_configuration_required")
		}
	}
	limits, _ := row["input_limits"].(map[string]any)
	for name, raw := range limits {
		if name == "prompt" {
			continue
		}
		limit, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if limit["required"] == true || limit["mode"] == "required" {
			return Plan{}, unpriced("reference_input_required")
		}
		if raw, exists := limit["min_count"]; exists {
			n, ok := integer(raw)
			if !ok || n.Sign() < 0 {
				return Plan{}, invalidCatalog()
			}
			if n.Sign() > 0 {
				return Plan{}, unpriced("reference_input_required")
			}
		}
	}
	pricing, ok := row["pricing"].(map[string]any)
	if !ok || pricing["billing"] != "per_image" || pricing["unit"] != "microUSD/image" {
		return Plan{}, unpriced("unsupported_price_unit")
	}
	base, err := microAmount(pricing["price_microusd"])
	if err != nil {
		return Plan{}, err
	}
	if _, err := microAmount(pricing["extra_input_image_price_microusd"]); err != nil {
		return Plan{}, err
	}
	plan := Plan{Model: opts.Model, Resolution: opts.Resolution, UnitUSD: decimalAmount(base, 6, 2), TotalUSD: decimalAmount(base, 6, 2), Credits: decimalAmount(base, 4, 0)}
	if prompt, ok := limits["prompt"].(map[string]any); ok {
		if raw, exists := prompt["max_length"]; exists {
			n, ok := integer(raw)
			if !ok || n.Sign() <= 0 || !n.IsInt64() || n.Int64() > 1024*1024 {
				return Plan{}, invalidCatalog()
			}
			plan.PromptMaxLength = int(n.Int64())
		}
	}
	return plan, nil
}
func integer(value any) (*big.Int, bool) {
	raw := ""
	switch v := value.(type) {
	case json.Number:
		raw = string(v)
	case int:
		raw = strconv.Itoa(v)
	case int64:
		raw = strconv.FormatInt(v, 10)
	default:
		return nil, false
	}
	if raw == "" || len(raw) > 121 {
		return nil, false
	}
	for i, r := range raw {
		if r < '0' || r > '9' {
			if !(i == 0 && r == '-') {
				return nil, false
			}
		}
	}
	n, ok := new(big.Int).SetString(raw, 10)
	return n, ok
}
func microAmount(raw any) (*big.Int, error) {
	value := ""
	switch v := raw.(type) {
	case string:
		value = v
	case json.Number:
		value = string(v)
	case int:
		value = strconv.Itoa(v)
	case int64:
		value = strconv.FormatInt(v, 10)
	default:
		return nil, unpriced("missing_price")
	}
	if len(value) > 256 || !decimalPattern.MatchString(value) {
		return nil, invalidCatalog()
	}
	exponent := 0
	if i := strings.IndexAny(value, "eE"); i >= 0 {
		n, err := strconv.Atoi(value[i+1:])
		if err != nil || n < -180 || n > 180 {
			return nil, invalidCatalog()
		}
		exponent = n
		value = value[:i]
	}
	if i := strings.IndexByte(value, '.'); i >= 0 {
		exponent -= len(value) - i - 1
		value = value[:i] + value[i+1:]
	}
	digits := strings.TrimLeft(value, "0")
	if digits == "" {
		digits = "0"
	}
	if len(digits) > 120 || exponent < -60 || exponent > 60 || (digits != "0" && len(digits)+exponent-1 > 60) {
		return nil, invalidCatalog()
	}
	n, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return nil, invalidCatalog()
	}
	power := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(abs(exponent))), nil)
	if exponent >= 0 {
		n.Mul(n, power)
	} else {
		quotient, remainder := new(big.Int), new(big.Int)
		quotient.QuoRem(n, power, remainder)
		if remainder.Sign() != 0 {
			return nil, invalidCatalog()
		}
		n = quotient
	}
	return n, nil
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func decimalAmount(n *big.Int, scale, minimum int) string {
	value := n.String()
	if scale > 0 {
		if len(value) <= scale {
			value = strings.Repeat("0", scale-len(value)+1) + value
		}
		i := len(value) - scale
		value = value[:i] + "." + value[i:]
		value = strings.TrimRight(strings.TrimRight(value, "0"), ".")
	}
	if minimum > 0 {
		i := strings.IndexByte(value, '.')
		if i < 0 {
			value += "."
			i = len(value) - 1
		}
		for len(value)-i-1 < minimum {
			value += "0"
		}
	}
	return value
}
