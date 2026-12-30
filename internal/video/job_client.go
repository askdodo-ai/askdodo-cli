package video

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/version"
)

// Queue sends exactly one request; its UUID remains recoverable after any uncertain
// outcome. The caller must durably save identity and obtain spend consent first.
func (client *Client) Queue(ctx context.Context, key string, request QueueRequest, idempotencyKey string) (QueueResponse, error) {
	if err := ValidateQueueRequest(request); err != nil {
		return QueueResponse{}, err
	}
	if !uuidV4Pattern.MatchString(idempotencyKey) {
		return QueueResponse{}, &Error{Kind: "invalid_request", Code: "invalid_idempotency_key", Operation: "queue"}
	}
	body, header, err := client.sendJob(ctx, key, QueueEndpoint, request, idempotencyKey, "queue")
	if err != nil {
		return QueueResponse{}, err
	}
	recoveryID := confirmedQueueID(header, nil)
	object, err := decodeJobObject(body)
	if err != nil {
		return QueueResponse{}, uncertainQueue(recoveryID)
	}
	recoveryID = confirmedQueueID(header, object)
	model, ok := object["model"].(string)
	if !ok || !modelPattern.MatchString(model) {
		return QueueResponse{}, uncertainQueue(recoveryID)
	}
	id, ok := object["queue_id"].(string)
	if !ok || !uuidPattern.MatchString(id) {
		return QueueResponse{}, uncertainQueue(recoveryID)
	}
	return QueueResponse{Model: model, QueueID: id, FetchedAt: time.Now().UTC().Format(time.RFC3339)}, nil
}

// Retrieve queries an existing task only. Polling and Retry-After scheduling belong
// to the caller; no status or error can cause this method to create another job.
func (client *Client) Retrieve(ctx context.Context, key string, identity Identity) (JobResponse, error) {
	if err := ValidateIdentity(identity); err != nil {
		return JobResponse{}, err
	}
	body, header, err := client.retrieveRequest(ctx, key, identity)
	if err != nil {
		return JobResponse{}, err
	}
	object, err := decodeJobObject(body)
	if err != nil {
		return JobResponse{}, invalidJob(identity.QueueID)
	}
	now := time.Now().UTC()
	result := JobResponse{FetchedAt: now.Format(time.RFC3339), RetryAfterSeconds: retryAfter(header.Get("Retry-After"), now)}
	status, ok := object["status"].(string)
	if !ok {
		return JobResponse{}, invalidJob(identity.QueueID)
	}
	result.Status = status
	switch status {
	case "PROCESSING":
		for _, field := range []string{"execution_duration", "average_execution_time"} {
			raw, exists := object[field]
			if !exists {
				continue
			}
			amount, ok := validMillis(raw)
			if !ok {
				return JobResponse{}, invalidJob(identity.QueueID)
			}
			if field == "execution_duration" {
				result.ExecutionDurationMillis = amount
			} else {
				result.AverageExecutionMillis = amount
			}
		}
		if result.RetryAfterSeconds == 0 {
			result.RetryAfterSeconds = 5
		}
	case "COMPLETED":
		videoURL, videoOK := object["video_url"].(string)
		downloadURL, downloadOK := object["download_url"].(string)
		expires, expiresOK := object["expires_at"].(string)
		if !videoOK || !downloadOK || !expiresOK {
			return JobResponse{}, invalidJob(identity.QueueID)
		}
		expiry, err := time.Parse(time.RFC3339Nano, expires)
		if err != nil || !expiry.After(now) {
			return JobResponse{}, &Error{Kind: "expired", Code: "output_expired", Operation: "retrieve", JobID: identity.QueueID}
		}
		if !validOutputURL(videoURL, identity.QueueID, "media") || !validOutputURL(downloadURL, identity.QueueID, "download") {
			return JobResponse{}, invalidJob(identity.QueueID)
		}
		result.VideoURL = videoURL
		result.DownloadURL = downloadURL
		result.ExpiresAt = expiry.UTC().Format(time.RFC3339Nano)
	default:
		return JobResponse{}, invalidJob(identity.QueueID)
	}
	return result, nil
}

func uncertainQueue(id string) *Error {
	return &Error{Kind: "invalid_response", Code: "invalid_queue_response", Operation: "queue", JobID: id, SubmissionUncertain: true}
}
func invalidJob(id string) *Error {
	return &Error{Kind: "invalid_response", Code: "invalid_job_response", Operation: "retrieve", JobID: id}
}

func (client *Client) retrieveRequest(ctx context.Context, key string, identity Identity) ([]byte, http.Header, error) {
	return client.sendJob(ctx, key, RetrieveEndpoint, identity, identity.QueueID, "retrieve")
}

func (client *Client) sendJob(ctx context.Context, key, endpoint string, body any, id, operation string) ([]byte, http.Header, error) {
	if !validKey(key) {
		return nil, nil, &Error{Kind: "authentication", Code: "missing_or_invalid_api_key", Operation: operation}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, nil, &Error{Kind: "invalid_request", Code: "invalid_request", Operation: operation}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, nil, &Error{Kind: "network", Code: "request_creation_failed", Operation: operation}
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", version.UserAgent())
	request.Close = true
	// Idempotency-Key makes Go consider POST replayable. Removing GetBody and
	// disabling connection reuse prevents transport-level automatic replay as well.
	request.GetBody = nil
	if operation == "queue" {
		request.Header.Set("Idempotency-Key", id)
	}
	response, err := client.singleRequestClient().Do(request)
	if err != nil {
		problem := transportError(ctx, err)
		problem.Operation = operation
		if operation == "retrieve" {
			problem.JobID = id
		}
		problem.SubmissionUncertain = operation == "queue"
		return nil, nil, problem
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil || len(payload) > maxResponseBytes {
		problem := invalidJob(id)
		if operation == "queue" {
			problem = uncertainQueue(confirmedQueueID(response.Header, nil))
		}
		problem.Operation = operation
		problem.SubmissionUncertain = operation == "queue"
		return nil, nil, problem
	}
	if response.StatusCode != http.StatusOK {
		problem := responseError(response.StatusCode, response.Header, payload, time.Now().UTC())
		problem.Operation = operation
		if operation == "retrieve" {
			problem.JobID = id
		}
		var envelope map[string]any
		if operation == "queue" {
			envelope, _ = decodeJSONObject(payload, true)
			problem.JobID = confirmedQueueID(response.Header, envelope)
		}
		problem.Terminal = operation == "retrieve" && strings.EqualFold(strings.TrimSpace(response.Header.Get("x-should-retry")), "false")
		problem.SubmissionUncertain = operation == "queue" && (response.StatusCode >= 500 || response.StatusCode < 400 || response.StatusCode == 408)
		if operation == "queue" && confirmedCreateDeadline(response.StatusCode, envelope) && problem.JobID == "" {
			problem.SubmissionUncertain = false
		}
		return nil, nil, problem
	}
	return payload, response.Header, nil
}

func (client *Client) singleRequestClient() *http.Client {
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport.(*http.Transport).Clone()
	}
	if standard, ok := transport.(*http.Transport); ok {
		clone := standard.Clone()
		clone.Proxy = nil
		clone.DisableKeepAlives = true
		transport = clone
	}
	timeout := client.Timeout
	if timeout <= 0 || timeout > 3*time.Minute {
		timeout = 30 * time.Second
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// confirmedQueueID never substitutes the client-assigned idempotency key. Only
// explicit, well-formed server evidence can become an application's remote ID.
func confirmedQueueID(header http.Header, envelope map[string]any) string {
	if id, ok := envelope["queue_id"].(string); ok && uuidPattern.MatchString(id) {
		return id
	}
	values := header.Values("x-askdodo-job-id")
	if len(values) == 1 && uuidPattern.MatchString(values[0]) {
		return values[0]
	}
	return ""
}

func confirmedCreateDeadline(status int, envelope map[string]any) bool {
	if status != http.StatusServiceUnavailable && status != http.StatusRequestTimeout {
		return false
	}
	detail, ok := envelope["error"].(map[string]any)
	return ok && detail["code"] == "create_deadline_exceeded"
}

func decodeJobObject(payload []byte) (map[string]any, error) {
	return decodeJSONObject(payload, false)
}

func decodeJSONObject(payload []byte, allowError bool) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return nil, invalidJob("")
	}
	result := map[string]any{}
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return nil, invalidJob("")
		}
		if _, exists := result[name]; exists || (name == "error" && !allowError) {
			return nil, invalidJob("")
		}
		if name == "error" && allowError {
			var raw json.RawMessage
			if err := decoder.Decode(&raw); err != nil {
				return nil, invalidJob("")
			}
			detail, err := decodeJSONObject(raw, false)
			if err != nil {
				return nil, err
			}
			result[name] = detail
			continue
		}
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, invalidJob("")
		}
		result[name] = value
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return nil, invalidJob("")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, invalidJob("")
	}
	return result, nil
}
