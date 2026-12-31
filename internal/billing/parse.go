package billing

import (
	"bytes"
	"encoding/json"
	"io"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var integerPattern = regexp.MustCompile(`^-?[0-9]+$`)

// decodeObject rejects duplicate fields, trailing documents and excessive nesting.
// Unknown fields can evolve upstream, but are never copied into public results.
func decodeObject(raw []byte) (map[string]any, error) {
	if !utf8.Valid(raw) {
		return nil, invalidResponse()
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	nodes := 0
	value, err := decodeValue(decoder, 0, &nodes)
	if err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, invalidResponse()
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, invalidResponse()
	}
	return object, nil
}
func decodeValue(decoder *json.Decoder, depth int, nodes *int) (any, error) {
	(*nodes)++
	if depth > 64 || *nodes > 200000 {
		return nil, invalidResponse()
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, invalidResponse()
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delimiter {
	case '{':
		result := map[string]any{}
		for decoder.More() {
			token, err := decoder.Token()
			key, ok := token.(string)
			if err != nil || !ok {
				return nil, invalidResponse()
			}
			if _, exists := result[key]; exists {
				return nil, invalidResponse()
			}
			value, err := decodeValue(decoder, depth+1, nodes)
			if err != nil {
				return nil, err
			}
			result[key] = value
		}
		closing, err := decoder.Token()
		if err != nil || closing != json.Delim('}') {
			return nil, invalidResponse()
		}
		return result, nil
	case '[':
		result := []any{}
		for decoder.More() {
			value, err := decodeValue(decoder, depth+1, nodes)
			if err != nil {
				return nil, err
			}
			result = append(result, value)
		}
		closing, err := decoder.Token()
		if err != nil || closing != json.Delim(']') {
			return nil, invalidResponse()
		}
		return result, nil
	default:
		return nil, invalidResponse()
	}
}
func intString(value int) string { return strconv.Itoa(value) }
func integerText(raw any, signed, allowNumber bool) (any, error) {
	if raw == nil {
		return nil, nil
	}
	value, ok := raw.(string)
	if !ok && allowNumber {
		if number, valid := raw.(json.Number); valid {
			value = string(number)
			ok = true
		}
	}
	if !ok || len(value) > 121 || !integerPattern.MatchString(value) {
		return nil, invalidResponse()
	}
	number, ok := new(big.Int).SetString(value, 10)
	if !ok || (!signed && number.Sign() < 0) {
		return nil, invalidResponse()
	}
	return number.String(), nil
}
func timestamp(raw any) (any, error) {
	if raw == nil {
		return nil, nil
	}
	value, ok := raw.(string)
	if !ok || len(value) > 64 {
		return nil, invalidResponse()
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil, invalidResponse()
	}
	return parsed.UTC().Format(time.RFC3339Nano), nil
}
func enumeration(raw any, values ...string) (any, error) {
	if raw == nil {
		return nil, nil
	}
	value, ok := raw.(string)
	if !ok || !oneOf(value, values...) {
		return nil, invalidResponse()
	}
	return value, nil
}
func model(raw any) (any, error) {
	if raw == nil {
		return nil, nil
	}
	value, ok := raw.(string)
	if !ok || !modelPattern.MatchString(value) {
		return nil, invalidResponse()
	}
	return value, nil
}
func requestInfo(raw map[string]any) (map[string]any, error) {
	id, ok := raw["request_id"].(string)
	if !ok {
		return nil, invalidResponse()
	}
	normalized, err := NormalizeRequestID(id)
	if err != nil {
		return nil, invalidResponse()
	}
	result := map[string]any{"request_id": normalized}
	result["model"], err = model(raw["model"])
	if err != nil {
		return nil, err
	}
	result["type"], err = enumeration(raw["type"], "TEXT", "IMAGE", "VIDEO", "AUDIO", "EMBEDDING", "DECISION")
	if err != nil {
		return nil, err
	}
	result["status"], err = enumeration(raw["status"], "RUNNING", "COMPLETED", "FAILED", "STOPPED")
	if err != nil {
		return nil, err
	}
	for _, field := range []string{"created_at", "finished_at", "accepted_at"} {
		result[field], err = timestamp(raw[field])
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
func filterMatches(row map[string]any, filter Filter) bool {
	if filter.Model != "" && row["model"] != filter.Model {
		return false
	}
	if filter.Type != "" && row["type"] != filter.Type {
		return false
	}
	if filter.Status != "" && row["status"] != filter.Status {
		return false
	}
	created, ok := row["created_at"].(string)
	if !ok {
		return false
	}
	value, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return false
	}
	lower, _ := time.Parse(time.RFC3339Nano, filter.From)
	upper, _ := time.Parse(time.RFC3339Nano, filter.To)
	return !value.Before(lower) && value.Before(upper)
}
func parseList(raw []byte, filter Filter) (map[string]any, error) {
	object, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	rows, ok := object["data"].([]any)
	if !ok || len(rows) > filter.Limit {
		return nil, invalidResponse()
	}
	results := []map[string]any{}
	seen := map[string]bool{}
	for _, rawRow := range rows {
		row, ok := rawRow.(map[string]any)
		if !ok {
			return nil, invalidResponse()
		}
		safe, err := requestInfo(row)
		if err != nil {
			return nil, err
		}
		id := safe["request_id"].(string)
		if seen[id] || !filterMatches(safe, filter) {
			return nil, invalidResponse()
		}
		seen[id] = true
		results = append(results, safe)
	}
	var cursor any
	if value := object["next_cursor"]; value != nil {
		candidate, ok := value.(string)
		if !ok || !validCursor(candidate) || candidate == filter.Cursor {
			return nil, invalidResponse()
		}
		cursor = candidate
	}
	var more any
	if _, present := object["next_cursor"]; present {
		more = cursor != nil
	}
	return map[string]any{"conditions": conditions(filter, true), "results": results, "next_cursor": cursor, "more": more}, nil
}
func microUSD(raw any) any {
	if raw == nil {
		return nil
	}
	value, _ := raw.(string)
	number, ok := new(big.Int).SetString(value, 10)
	if !ok {
		return nil
	}
	negative := number.Sign() < 0
	number.Abs(number)
	digits := number.String()
	if len(digits) < 7 {
		digits = strings.Repeat("0", 7-len(digits)) + digits
	}
	split := len(digits) - 6
	digits = digits[:split] + "." + digits[split:]
	digits = strings.TrimRight(digits, "0")
	if strings.HasSuffix(digits, ".") {
		digits += "00"
	} else if len(digits)-strings.IndexByte(digits, '.')-1 < 2 {
		digits += "0"
	}
	if negative {
		digits = "-" + digits
	}
	return digits
}
func bigint(raw any) *big.Int {
	if value, ok := raw.(string); ok {
		n, _ := new(big.Int).SetString(value, 10)
		return n
	}
	return nil
}
