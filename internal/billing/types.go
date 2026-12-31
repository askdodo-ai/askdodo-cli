// Package billing reads calling-key usage and reconciles exact ledger amounts.
package billing

import (
	"regexp"
	"strings"
	"time"
)

const Endpoint = "https://gateway.askdodo.com/api/v1/billing/usage"

// Filter describes a single fixed UTC window. A cursor must be reused with the
// same explicit window and selectors; it is opaque and must not be decoded.
type Filter struct {
	From, To, Model, Type, Status, Cursor string
	Limit                                 int
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)
var cursorPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func NormalizeRequestID(value string) (string, error) {
	if !uuidPattern.MatchString(value) {
		return "", invalidOptions()
	}
	return strings.ToLower(value), nil
}
func ValidateRequestID(value string) error { _, err := NormalizeRequestID(value); return err }

// NormalizeFilter materializes defaults exactly once, preventing a moving to/from
// window from invalidating subsequent cursor requests. The original bounds must
// be explicitly supplied when resuming a cursor in another command.
func NormalizeFilter(filter Filter, now time.Time) (Filter, error) {
	if filter.Cursor != "" && (!validCursor(filter.Cursor) || filter.From == "" || filter.To == "") {
		return Filter{}, invalidOptions()
	}
	if filter.Model != "" && !modelPattern.MatchString(filter.Model) {
		return Filter{}, invalidOptions()
	}
	if filter.Type != "" && !oneOf(filter.Type, "TEXT", "IMAGE", "VIDEO", "AUDIO", "EMBEDDING", "DECISION") {
		return Filter{}, invalidOptions()
	}
	if filter.Status != "" && !oneOf(filter.Status, "RUNNING", "COMPLETED", "FAILED", "STOPPED") {
		return Filter{}, invalidOptions()
	}
	if filter.Limit == 0 {
		filter.Limit = 20
	}
	if filter.Limit < 1 || filter.Limit > 100 {
		return Filter{}, invalidOptions()
	}
	upper := now.UTC()
	var err error
	if filter.To != "" {
		upper, err = time.Parse(time.RFC3339Nano, filter.To)
		if err != nil {
			return Filter{}, invalidOptions()
		}
	}
	lower := upper.Add(-7 * 24 * time.Hour)
	if filter.From != "" {
		lower, err = time.Parse(time.RFC3339Nano, filter.From)
		if err != nil {
			return Filter{}, invalidOptions()
		}
	}
	if !lower.Before(upper) || upper.Sub(lower) > 90*24*time.Hour {
		return Filter{}, invalidOptions()
	}
	filter.From = lower.UTC().Format(time.RFC3339Nano)
	filter.To = upper.UTC().Format(time.RFC3339Nano)
	return filter, nil
}
func conditions(filter Filter, paging bool) map[string]any {
	result := map[string]any{"from": filter.From, "to": filter.To, "model": nil, "type": nil, "status": nil}
	if filter.Model != "" {
		result["model"] = filter.Model
	}
	if filter.Type != "" {
		result["type"] = filter.Type
	}
	if filter.Status != "" {
		result["status"] = filter.Status
	}
	if paging {
		result["limit"] = filter.Limit
		result["cursor"] = nil
		if filter.Cursor != "" {
			result["cursor"] = filter.Cursor
		}
	}
	return result
}
func oneOf(value string, values ...string) bool {
	for _, candidate := range values {
		if value == candidate {
			return true
		}
	}
	return false
}

func validCursor(value string) bool {
	return len(value) > 0 && len(value) <= 4096 && cursorPattern.MatchString(value)
}
