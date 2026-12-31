package image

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

const maxResponseBytes = 1024 * 1024

type Client struct {
	Transport http.RoundTripper
	Timeout   time.Duration
}

func NewClient() *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Client{Transport: transport, Timeout: 30 * time.Second}
}

// Generate submits one authorized image with a pre-saved client UUID. Neither this
// method nor its transport retries; all uncertain outcomes require status recovery.
func (client *Client) Generate(ctx context.Context, key, prompt string, plan Plan, idempotencyKey string) (Response, error) {
	if err := ValidateOptions(Options{Model: plan.Model, Resolution: plan.Resolution}); err != nil {
		return Response{}, err
	}
	if err := ValidatePrompt(prompt, plan); err != nil {
		return Response{}, err
	}
	if !uuidV4Pattern.MatchString(idempotencyKey) {
		return Response{}, &Error{Kind: "invalid_request", Code: "invalid_idempotency_key", Operation: "generate"}
	}
	request := struct {
		Model      string `json:"model"`
		Prompt     string `json:"prompt"`
		Resolution string `json:"resolution"`
		Format     string `json:"response_format"`
		Count      int    `json:"n"`
	}{plan.Model, prompt, plan.Resolution, "url", 1}
	encoded, err := json.Marshal(request)
	if err != nil {
		return Response{}, invalidRequest("prompt")
	}
	raw, header, status, err := client.send(ctx, key, http.MethodPost, GenerateEndpoint, encoded, idempotencyKey, "generate")
	if err != nil {
		return Response{}, err
	}
	response, err := parseResponse(raw, header, status, "")
	if err != nil {
		problem := unknownSubmission(confirmedJobID(header, raw))
		return Response{}, problem
	}
	response.Model = plan.Model
	return response, nil
}

// Status is a read-only GET and cannot create or restart a task. The explicit URL
// format avoids a base64 response and keeps downloads on a separate keyless client.
func (client *Client) Status(ctx context.Context, key string, identity Identity) (Response, error) {
	if err := ValidateIdentity(identity); err != nil {
		return Response{}, err
	}
	raw, header, status, err := client.send(ctx, key, http.MethodGet, StatusEndpoint+identity.JobID+"?response_format=url", nil, identity.JobID, "status")
	if err != nil {
		return Response{}, err
	}
	return parseResponse(raw, header, status, identity.JobID)
}

func (client *Client) send(ctx context.Context, key, method, endpoint string, body []byte, id, operation string) ([]byte, http.Header, int, error) {
	if !validKey(key) {
		return nil, nil, 0, &Error{Kind: "authentication", Code: "missing_or_invalid_api_key", Operation: operation}
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, 0, &Error{Kind: "local", Code: "request_creation_failed", Operation: operation}
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", version.UserAgent())
	request.Close = true
	request.GetBody = nil
	if operation == "generate" {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Prefer", "respond-async")
		request.Header.Set("Idempotency-Key", id)
	}
	response, err := client.singleRequestClient().Do(request)
	if err != nil {
		problem := transportError(ctx, err)
		problem.Operation = operation
		if operation == "status" {
			problem.JobID = id
		} else {
			problem.SubmissionUncertain = true
		}
		return nil, nil, 0, problem
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil || len(payload) > maxResponseBytes {
		problem := invalidResponse(id, operation)
		if operation == "generate" {
			problem = unknownSubmission(confirmedJobID(response.Header, nil))
		}
		return nil, nil, response.StatusCode, problem
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusAccepted {
		problem := responseError(response.StatusCode, response.Header, payload, time.Now().UTC())
		problem.Operation = operation
		if operation == "status" {
			problem.JobID = id
		} else {
			problem.JobID = confirmedJobID(response.Header, payload)
		}
		problem.Terminal = operation == "status" && strings.EqualFold(strings.TrimSpace(response.Header.Get("x-should-retry")), "false")
		problem.SubmissionUncertain = operation == "generate" && (response.StatusCode >= 500 || response.StatusCode < 400 || response.StatusCode == 408 || problem.JobID != "")
		if operation == "generate" && problem.JobID == "" && confirmedDeadline(response.StatusCode, payload) {
			problem.SubmissionUncertain = false
		}
		return nil, nil, response.StatusCode, problem
	}
	return payload, response.Header, response.StatusCode, nil
}

func (client *Client) singleRequestClient() *http.Client {
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport.(*http.Transport).Clone()
	}
	if standard, ok := transport.(*http.Transport); ok {
		copy := standard.Clone()
		copy.Proxy = nil
		copy.DisableKeepAlives = true
		transport = copy
	}
	timeout := client.Timeout
	if timeout <= 0 || timeout > 3*time.Minute {
		timeout = 30 * time.Second
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
