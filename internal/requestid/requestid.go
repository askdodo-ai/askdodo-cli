// Package requestid parses a single safe gateway receipt identifier.
package requestid

import (
	"net/http"
	"regexp"
	"strings"
)

// The gateway creates this UUID independently from provider JSON identifiers.
// Multiple fields/values, merged lists, whitespace and control bytes are rejected.
var billingIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

// FromHeader returns a canonical UUID only for one unambiguous x-request-id value.
// A parsed identifier alone does not establish billing or settlement.
func FromHeader(header http.Header) string {
	count, value := 0, ""
	for name, values := range header {
		if !strings.EqualFold(name, "x-request-id") {
			continue
		}
		for _, entry := range values {
			count++
			value = entry
		}
	}
	if count != 1 || len(value) != 36 || !billingIDPattern.MatchString(value) {
		return ""
	}
	return strings.ToLower(value)
}
