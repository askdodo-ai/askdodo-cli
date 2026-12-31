// Package image estimates and submits one explicitly authorized text-to-image job.
package image

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode/utf8"
)

const GenerateEndpoint = "https://gateway.askdodo.com/api/v1/images/generations"
const StatusEndpoint = "https://gateway.askdodo.com/api/v1/images/"

type Options struct{ Model, Resolution string }

// Plan is one exact public catalog row, without references or optional services.
type Plan struct {
	Model, Resolution, UnitUSD, TotalUSD, Credits string
	PromptMaxLength                               int
}
type Identity struct{ JobID string }

// Response includes a private capability URL, which must never be logged or printed.
type Response struct {
	Model, JobID, Status, FetchedAt, ImageURL, ExpiresAt string
	RetryAfterSeconds                                    int
}

func (Response) String() string   { return "image.Response[private links redacted]" }
func (Response) GoString() string { return "image.Response[private links redacted]" }

type DownloadResponse struct {
	Path  string
	Bytes int64
}

var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)
var resolutionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var uuidV4Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func ValidateOptions(opts Options) error {
	if !modelPattern.MatchString(opts.Model) {
		return invalidRequest("model")
	}
	if !resolutionPattern.MatchString(opts.Resolution) {
		return invalidRequest("resolution")
	}
	return nil
}
func ValidateIdentity(identity Identity) error {
	if !uuidPattern.MatchString(identity.JobID) {
		return &Error{Kind: "invalid_request", Code: "invalid_job_identity", Operation: "status"}
	}
	return nil
}
func ValidatePrompt(prompt string, plan Plan) error {
	if !utf8.ValidString(prompt) || strings.TrimSpace(prompt) == "" || len(prompt) > 1024*1024 {
		return invalidRequest("prompt")
	}
	if plan.PromptMaxLength > 0 {
		length := 0
		for _, r := range prompt {
			length++
			if r > 0xffff {
				length++
			}
		}
		if length > plan.PromptMaxLength {
			return invalidRequest("prompt")
		}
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
func NewIdempotencyKey() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", &Error{Kind: "local", Code: "identity_creation_failed"}
	}
	raw[6] = (raw[6] & 15) | 64
	raw[8] = (raw[8] & 63) | 128
	s := hex.EncodeToString(raw)
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], nil
}
