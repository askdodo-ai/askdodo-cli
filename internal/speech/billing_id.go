package speech

import (
	"net/http"
	"regexp"
	"strings"
)

// The gateway creates this UUID independently from provider JSON identifiers.
// Multiple fields/values, merged lists, whitespace and control bytes are rejected.
var billingIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

func billingRequestID(header http.Header) string {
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
