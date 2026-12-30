// Package video obtains authenticated, free video quotes without creating jobs.
package video

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// Endpoint is the only destination accepted by the quote client.
const Endpoint = "https://gateway.askdodo.com/api/v1/video/quote"

// Request deliberately excludes prompts, media, queue controls and advanced fields.
// A quote covers one text-to-video output at the chosen duration and resolution.
type Request struct {
	Model      string      `json:"model"`
	Resolution string      `json:"resolution"`
	Duration   json.Number `json:"duration"`
	Input      string      `json:"input"`
}

// Response contains validated amounts only, never arbitrary upstream strings.
// QuoteUSD is an estimate in dollars, not credits or a locked future job price.
type Response struct {
	QuoteUSD  string
	Credits   string
	FetchedAt string
}

var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)
var resolutionPattern = regexp.MustCompile(`^[a-z0-9]{1,32}$`)
var durationPattern = regexp.MustCompile(`^[1-9][0-9]?$`)

// ValidateRequest rejects source-dependent operations and queue-only fields by type.
// The minimal text contract accepts integer seconds from 1 through 60; model-specific
// availability must additionally be checked against the current public catalog.
func ValidateRequest(request Request) error {
	if !modelPattern.MatchString(request.Model) {
		return invalidRequest("model")
	}
	if !resolutionPattern.MatchString(request.Resolution) {
		return invalidRequest("resolution")
	}
	if request.Input != "text" {
		return invalidRequest("input")
	}
	raw := string(request.Duration)
	if !durationPattern.MatchString(raw) {
		return invalidRequest("duration")
	}
	duration, err := strconv.Atoi(raw)
	if err != nil || duration > 60 {
		return invalidRequest("duration")
	}
	return nil
}

func validKey(key string) bool {
	if key == "" || len(key) > 4096 || strings.TrimSpace(key) != key {
		return false
	}
	for _, r := range key {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}
