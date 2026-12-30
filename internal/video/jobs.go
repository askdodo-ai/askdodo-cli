package video

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	QueueEndpoint    = "https://gateway.askdodo.com/api/v1/video/queue"
	RetrieveEndpoint = "https://gateway.askdodo.com/api/v1/video/retrieve"
)

// QueueRequest contains one text-only generation. Its string representation is redacted.
type QueueRequest struct {
	Model      string      `json:"model"`
	Prompt     string      `json:"prompt"`
	Resolution string      `json:"resolution"`
	Duration   json.Number `json:"duration"`
}

func (QueueRequest) String() string   { return "video.QueueRequest[redacted]" }
func (QueueRequest) GoString() string { return "video.QueueRequest[redacted]" }

type Identity struct {
	Model   string `json:"model"`
	QueueID string `json:"queue_id"`
}
type QueueResponse struct{ Model, QueueID, FetchedAt string }

// JobResponse contains private capability links. Never log or print these links.
type JobResponse struct {
	Status, VideoURL, DownloadURL, ExpiresAt, FetchedAt string
	RetryAfterSeconds                                   int
	ExecutionDurationMillis, AverageExecutionMillis     json.Number
}

func (JobResponse) String() string   { return "video.JobResponse[private links redacted]" }
func (JobResponse) GoString() string { return "video.JobResponse[private links redacted]" }

type DownloadResponse struct {
	Path  string
	Bytes int64
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var uuidV4Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// NewIdempotencyKey makes the client-assigned task identity to save before queueing.
func NewIdempotencyKey() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", &Error{Kind: "local", Code: "identity_creation_failed", Operation: "queue"}
	}
	raw[6] = (raw[6] & 15) | 64
	raw[8] = (raw[8] & 63) | 128
	value := hex.EncodeToString(raw)
	return value[:8] + "-" + value[8:12] + "-" + value[12:16] + "-" + value[16:20] + "-" + value[20:], nil
}
func ValidateQueueRequest(request QueueRequest) error {
	if err := ValidateRequest(Request{Model: request.Model, Resolution: request.Resolution, Duration: request.Duration, Input: "text"}); err != nil {
		return err
	}
	// The selected catalog supplies the exact model limit; bound local memory first.
	if !utf8.ValidString(request.Prompt) || strings.TrimSpace(request.Prompt) == "" || len(request.Prompt) > 1024*1024 {
		return &Error{Kind: "invalid_request", Code: "invalid_prompt", Param: "prompt", Operation: "queue"}
	}
	return nil
}
func ValidateIdentity(identity Identity) error {
	if !modelPattern.MatchString(identity.Model) || !uuidPattern.MatchString(identity.QueueID) {
		return &Error{Kind: "invalid_request", Code: "invalid_job_identity", Operation: "retrieve"}
	}
	return nil
}
func validMillis(value any) (json.Number, bool) {
	raw, ok := value.(json.Number)
	if !ok || len(raw) > 20 {
		return "", false
	}
	n, err := strconv.ParseUint(string(raw), 10, 64)
	if err != nil {
		return "", false
	}
	return json.Number(strconv.FormatUint(n, 10)), true
}
