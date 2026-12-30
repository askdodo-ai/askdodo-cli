package video

import (
	"encoding/json"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

var amountPattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?(?:[eE]([+-]?[0-9]+))?$`)

// quoteAmount validates a JSON number before allocating big integers. Limits mirror
// the catalog estimator: at most 120 coefficient digits and a decimal scale +/-60.
func quoteAmount(raw json.Number) (string, string, error) {
	value := string(raw)
	if len(value) > 256 || !amountPattern.MatchString(value) {
		return "", "", invalidQuote()
	}
	exponent := 0
	if index := strings.IndexAny(value, "eE"); index >= 0 {
		n, err := strconv.Atoi(value[index+1:])
		if err != nil || n < -180 || n > 180 {
			return "", "", invalidQuote()
		}
		exponent = n
		value = value[:index]
	}
	if index := strings.IndexByte(value, '.'); index >= 0 {
		exponent -= len(value) - index - 1
		value = value[:index] + value[index+1:]
	}
	digits := strings.TrimLeft(value, "0")
	if digits == "" {
		digits = "0"
	}
	if len(digits) > 120 || exponent < -60 || exponent > 60 || (digits != "0" && len(digits)+exponent-1 > 60) {
		return "", "", invalidQuote()
	}
	coefficient, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return "", "", invalidQuote()
	}
	scale := 0
	if exponent > 0 {
		coefficient.Mul(coefficient, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exponent)), nil))
	} else {
		scale = -exponent
	}
	usd := formatAmount(coefficient, scale, 2)
	credits := formatAmount(new(big.Int).Mul(coefficient, big.NewInt(100)), scale, 0)
	return usd, credits, nil
}

func formatAmount(coefficient *big.Int, scale, minimumPlaces int) string {
	digits := coefficient.String()
	if scale > 0 {
		if len(digits) <= scale {
			digits = strings.Repeat("0", scale-len(digits)+1) + digits
		}
		split := len(digits) - scale
		digits = digits[:split] + "." + digits[split:]
		digits = strings.TrimRight(strings.TrimRight(digits, "0"), ".")
	}
	if minimumPlaces > 0 {
		index := strings.IndexByte(digits, '.')
		if index < 0 {
			digits += "."
			index = len(digits) - 1
		}
		digits += strings.Repeat("0", maxInt(0, minimumPlaces-(len(digits)-index-1)))
	}
	return digits
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func invalidQuote() *Error { return &Error{Kind: "invalid_response", Code: "invalid_quote_response"} }
