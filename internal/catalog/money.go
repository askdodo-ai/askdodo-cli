package catalog

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

var decimalPattern = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE]([+-]?[0-9]+))?$`)

// decimal parses bounded decimal text before allocating powers, never through float.
// The limits match the Python implementation's 120 digits and exponent +/-60.
func decimal(raw string) (*big.Rat, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 256 || !decimalPattern.MatchString(raw) {
		return nil, fmt.Errorf("invalid published monetary amount")
	}
	sign := 1
	if raw[0] == '+' || raw[0] == '-' {
		if raw[0] == '-' {
			sign = -1
		}
		raw = raw[1:]
	}
	exponent := 0
	if pos := strings.IndexAny(raw, "eE"); pos >= 0 {
		e, err := strconv.Atoi(raw[pos+1:])
		if err != nil || e < -180 || e > 180 {
			return nil, fmt.Errorf("published amount exceeds supported numeric precision")
		}
		exponent = e
		raw = raw[:pos]
	}
	if pos := strings.IndexByte(raw, '.'); pos >= 0 {
		exponent -= len(raw) - pos - 1
		raw = raw[:pos] + raw[pos+1:]
	}
	digits := strings.TrimLeft(raw, "0")
	if digits == "" {
		digits = "0"
	}
	if len(digits) > 120 || exponent < -60 || exponent > 60 || (digits != "0" && len(digits)+exponent-1 > 60) {
		return nil, fmt.Errorf("published amount exceeds supported numeric precision")
	}
	coefficient, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return nil, fmt.Errorf("invalid published monetary amount")
	}
	if sign < 0 && coefficient.Sign() != 0 {
		return nil, fmt.Errorf("published monetary amount must be finite and nonnegative")
	}
	power := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(abs(exponent))), nil)
	if exponent >= 0 {
		coefficient.Mul(coefficient, power)
		return new(big.Rat).SetInt(coefficient), nil
	}
	return new(big.Rat).SetFrac(coefficient, power), nil
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func money(value any) (*big.Rat, error) {
	var raw string
	switch v := value.(type) {
	case string:
		raw = v
	case json.Number:
		raw = string(v)
	case int:
		raw = strconv.Itoa(v)
	case int64:
		raw = strconv.FormatInt(v, 10)
	case uint64:
		raw = strconv.FormatUint(v, 10)
	default:
		return nil, fmt.Errorf("invalid published monetary amount (decimal text required)")
	}
	return decimal(raw)
}
func mulInt(value *big.Rat, count int) *big.Rat {
	return new(big.Rat).Mul(value, new(big.Rat).SetInt64(int64(count)))
}
func divide(value *big.Rat, denominator int64) *big.Rat {
	return new(big.Rat).Quo(value, new(big.Rat).SetInt64(denominator))
}

// number emits all decimal places exactly; arithmetic only introduces powers of ten.
func number(value *big.Rat) string {
	denominator := new(big.Int).Set(value.Denom())
	two, five := 0, 0
	for denominator.Bit(0) == 0 {
		denominator.Rsh(denominator, 1)
		two++
	}
	fiveInt := big.NewInt(5)
	for new(big.Int).Mod(denominator, fiveInt).Sign() == 0 {
		denominator.Quo(denominator, fiveInt)
		five++
	}
	places := two
	if five > places {
		places = five
	}
	result := value.FloatString(places)
	if strings.Contains(result, ".") {
		result = strings.TrimRight(strings.TrimRight(result, "0"), ".")
	}
	return result
}
func usd(value *big.Rat) string {
	s := number(value)
	pos := strings.IndexByte(s, '.')
	if pos < 0 {
		return s + ".00"
	}
	for len(s)-pos-1 < 2 {
		s += "0"
	}
	return s
}
func mulCount(value *big.Rat, count json.Number) *big.Rat {
	n, _ := integer(count)
	return new(big.Rat).Mul(value, new(big.Rat).SetInt(n))
}

func priced(item Object, unit *big.Rat, count json.Number, budget *big.Rat) Object {
	total := mulCount(unit, count)
	item["status"] = "estimated"
	item["unit_usd"] = usd(unit)
	item["total_usd"] = usd(total)
	item["credits"] = number(mulInt(total, 100))
	item["within_budget"] = nil
	item["reasons"] = []string{}
	if budget != nil {
		item["within_budget"] = total.Cmp(budget) <= 0
		item["budget_remaining_usd"] = usd(new(big.Rat).Sub(budget, total))
	}
	return item
}
