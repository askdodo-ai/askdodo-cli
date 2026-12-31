package image

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

func parseResponse(raw []byte, header http.Header, httpStatus int, expected string) (Response, error) {
	object, err := decodeObject(raw, false)
	if err != nil {
		return Response{}, invalidResponse(expected, "status")
	}
	id := confirmedJobID(header, raw)
	if id == "" || (expected != "" && id != expected) {
		return Response{}, invalidResponse(expected, "status")
	}
	status, ok := object["status"].(string)
	if !ok {
		return Response{}, invalidResponse(id, "status")
	}
	now := time.Now().UTC()
	response := Response{JobID: id, Status: status, FetchedAt: now.Format(time.RFC3339), RetryAfterSeconds: retryAfter(header.Get("Retry-After"), now)}
	switch status {
	case "PROCESSING":
		if httpStatus != http.StatusAccepted {
			return Response{}, invalidResponse(id, "status")
		}
		if response.RetryAfterSeconds == 0 {
			response.RetryAfterSeconds = 2
		}
	case "COMPLETED":
		if httpStatus != http.StatusOK {
			return Response{}, invalidResponse(id, "status")
		}
		items, ok := object["data"].([]any)
		if !ok || len(items) != 1 {
			return Response{}, invalidResponse(id, "status")
		}
		item, ok := items[0].(map[string]any)
		if !ok {
			return Response{}, invalidResponse(id, "status")
		}
		uri, urlOK := item["url"].(string)
		expires, expiresOK := item["expires_at"].(string)
		if !urlOK || !expiresOK || !validOutputURL(uri, id) {
			return Response{}, invalidResponse(id, "status")
		}
		expiry, err := time.Parse(time.RFC3339Nano, expires)
		if err != nil {
			return Response{}, invalidResponse(id, "status")
		}
		if !expiry.After(now) {
			return Response{}, &Error{Kind: "expired", Code: "output_expired", Operation: "status", JobID: id}
		}
		response.ImageURL = uri
		response.ExpiresAt = expiry.UTC().Format(time.RFC3339Nano)
	default:
		return Response{}, invalidResponse(id, "status")
	}
	return response, nil
}
func unknownSubmission(id string) *Error {
	return &Error{Kind: "invalid_response", Code: "invalid_generation_response", Operation: "generate", JobID: id, SubmissionUncertain: true}
}
func invalidResponse(id, operation string) *Error {
	return &Error{Kind: "invalid_response", Code: "invalid_job_response", Operation: operation, JobID: id}
}
func confirmedJobID(header http.Header, raw []byte) string {
	if object, err := decodeObject(raw, true); err == nil {
		if id, ok := object["job_id"].(string); ok && uuidPattern.MatchString(id) {
			return id
		}
		if detail, ok := object["error"].(map[string]any); ok {
			if id, ok := detail["job_id"].(string); ok && uuidPattern.MatchString(id) {
				return id
			}
		}
	}
	values := header.Values("x-askdodo-job-id")
	if len(values) == 1 && uuidPattern.MatchString(values[0]) {
		return values[0]
	}
	return ""
}
func confirmedDeadline(status int, raw []byte) bool {
	if status != http.StatusServiceUnavailable && status != http.StatusRequestTimeout {
		return false
	}
	object, err := decodeObject(raw, true)
	if err != nil {
		return false
	}
	detail, ok := object["error"].(map[string]any)
	return ok && detail["code"] == "create_deadline_exceeded"
}
func decodeObject(raw []byte, allowError bool) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return nil, invalidResponse("", "status")
	}
	object := map[string]any{}
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return nil, invalidResponse("", "status")
		}
		if _, exists := object[name]; exists || (name == "error" && !allowError) {
			return nil, invalidResponse("", "status")
		}
		if name == "error" && allowError {
			var nested json.RawMessage
			if decoder.Decode(&nested) != nil {
				return nil, invalidResponse("", "status")
			}
			detail, err := decodeObject(nested, false)
			if err != nil {
				return nil, err
			}
			object[name] = detail
			continue
		}
		var value any
		if decoder.Decode(&value) != nil {
			return nil, invalidResponse("", "status")
		}
		object[name] = value
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return nil, invalidResponse("", "status")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, invalidResponse("", "status")
	}
	return object, nil
}
