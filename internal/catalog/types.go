// Package catalog inspects public model declarations and computes read-only estimates.
package catalog

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
)

// Object is a decoded JSON object. Numbers must retain their original JSON text.
type Object = map[string]any

// Options describes one public catalog query. Callers supply explicit defaults.
type Options struct {
	Command, Type, Search, Resolution, AspectRatio, BudgetUSD string
	IDs                                                       []string
	RequireZDR, RequireTEE, Audio                             bool
	Seconds                                                   []int
	Clips, InputTokens, OutputTokens, Requests                json.Number
}

const privacyNote = "Published inference prompt/response claims only. Uploaded files, generated media, " +
	"tools, account, billing, security and support records have separate retention boundaries. " +
	"TEE does not establish end-to-end encryption or request attestation."
const estimateNote = "API catalog estimates only; no price lock or job submitted. Independent alternatives, " +
	"not an aggregate purchase. One successful output per request; excludes retries, external tools " +
	"and settlement rounding. Video excludes references and extras. Text uses uncached rates. " +
	"Studio prices may differ."

func object(value any) (Object, bool) { v, ok := value.(map[string]any); return v, ok }
func array(value any) ([]any, bool)   { v, ok := value.([]any); return v, ok }
func text(value any) string           { v, _ := value.(string); return v }
func copyInto(dst, src Object) {
	for k, v := range src {
		dst[k] = v
	}
}
func same(a, b any) bool {
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	}
	return false
}
func rowType(row Object) (string, error) {
	if _, ok := row["dodo"]; ok {
		return "text", nil
	}
	for _, field := range []string{"capability", "input_kind", "resolution", "durations"} {
		if _, ok := row[field]; ok {
			return "video", nil
		}
	}
	return "", fmt.Errorf("catalog row has no recognizable text or video metadata")
}
func integer(value any) (*big.Int, bool) {
	var raw string
	switch v := value.(type) {
	case json.Number:
		raw = string(v)
	case int:
		raw = strconv.Itoa(v)
	case int64:
		raw = strconv.FormatInt(v, 10)
	case int32:
		raw = strconv.FormatInt(int64(v), 10)
	case uint64:
		raw = strconv.FormatUint(v, 10)
	case uint:
		raw = strconv.FormatUint(uint64(v), 10)
	default:
		return nil, false
	}
	if len(raw) > 121 || raw == "" {
		return nil, false
	}
	for i, c := range raw {
		if c < '0' || c > '9' {
			if !(i == 0 && c == '-') {
				return nil, false
			}
		}
	}
	n, ok := new(big.Int).SetString(raw, 10)
	return n, ok
}
func needTokens(opts Options) *big.Int {
	inp, _ := integer(opts.InputTokens)
	out, _ := integer(opts.OutputTokens)
	return new(big.Int).Add(inp, out)
}
func matching(rows []Object, id string) []Object {
	out := []Object{}
	for _, r := range rows {
		if r["id"] == id {
			out = append(out, r)
		}
	}
	return out
}
func uniqueStrings(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range values {
		if !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return out
}
func uniqueInts(values []int) []int {
	out := []int{}
	seen := map[int]bool{}
	for _, v := range values {
		if !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return out
}
func unknownStatus(value any) bool {
	switch value {
	case "missing", "ambiguous", "quote_required", "unknown", "unsupported":
		return true
	}
	return false
}
func failure(id, status, reason string) Object {
	return Object{"id": id, "status": status, "unit_usd": nil, "total_usd": nil, "credits": nil, "within_budget": nil, "reasons": []string{reason}}
}
func unknown(item Object, reason string, status ...string) Object {
	s := "quote_required"
	if len(status) > 0 {
		s = status[0]
	}
	item["status"] = s
	item["reasons"] = []string{reason}
	item["hint"] = "Inspect the current model documentation and obtain an explicit matching quote; no fallback price is used."
	return item
}

func countValue(value json.Number) *big.Int { n, _ := integer(value); return n }
