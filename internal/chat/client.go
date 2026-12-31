package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/askdodo-ai/askdodo-cli/internal/requestid"
	"github.com/askdodo-ai/askdodo-cli/internal/version"
)

const Endpoint = "https://gateway.askdodo.com/api/v1/chat/completions"

type Error struct {
	Kind, Code          string
	BillingRequestID    string
	HTTPStatus          int
	SubmissionUncertain bool
}

func (err *Error) Error() string {
	switch err.Kind {
	case "invalid_request":
		return "The chat parameters or private input are invalid."
	case "catalog_unknown":
		return "The current catalog cannot establish this text request's protocol, capacity, or price."
	case "policy":
		return "The selected model does not meet the required privacy claims."
	case "authentication":
		return "Chat requires a valid API key and enabled account access."
	case "canceled":
		return "The chat request was canceled; inspect account Usage before any new request."
	default:
		return "The chat request could not be confirmed; inspect account Usage and do not retry automatically."
	}
}
func problem(kind, code string) *Error { return &Error{Kind: kind, Code: code} }

type Usage struct{ InputTokens, OutputTokens, TotalTokens json.Number }
type Response struct {
	ID, Model, Text, Refusal, FinishReason, FetchedAt string
	BillingRequestID                                  string
	Usage                                             Usage
	Complete, UsageKnown                              bool
}

type Client struct {
	Transport http.RoundTripper
	Timeout   time.Duration
}

func NewClient() *Client { return &Client{Timeout: 120 * time.Second} }

// Execute performs exactly one non-streaming user-message request. It never
// invokes tools, follows redirects, or replays an uncertain paid operation.
func (client *Client) Execute(ctx context.Context, key, prompt string, plan Plan) (result Response, executeErr error) {
	if strings.TrimSpace(prompt) == "" || !utf8.ValidString(prompt) || len(prompt) > 1024*1024 || plan.MaxTokens <= 0 {
		return Response{}, problem("invalid_request", "invalid_input")
	}
	if key == "" || len(key) > 4096 || strings.ContainsAny(key, "\r\n\t ") {
		return Response{}, problem("authentication", "invalid_key")
	}
	body, err := json.Marshal(map[string]any{"model": plan.Model, "messages": []map[string]string{{"role": "user", "content": prompt}}, "max_tokens": plan.MaxTokens, "stream": false, "n": 1})
	if err != nil {
		return Response{}, problem("invalid_request", "invalid_input")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, Endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, problem("invalid_request", "invalid_input")
	}
	request.GetBody = nil
	request.Close = true
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", version.UserAgent())
	transport := client.Transport
	if transport == nil {
		clone := http.DefaultTransport.(*http.Transport).Clone()
		clone.Proxy = nil
		clone.DisableKeepAlives = true
		defer clone.CloseIdleConnections()
		transport = clone
	}
	timeout := client.Timeout
	if timeout <= 0 || timeout > 3*time.Minute {
		timeout = 120 * time.Second
	}
	httpClient := &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := httpClient.Do(request)
	if response != nil {
		identifier := requestid.FromHeader(response.Header)
		defer func() {
			result.BillingRequestID = identifier
			if failure, ok := executeErr.(*Error); ok {
				failure.BillingRequestID = identifier
			}
		}()
	}
	if err != nil {
		kind := "network"
		if ctx.Err() != nil {
			kind = "canceled"
		}
		return Response{}, &Error{Kind: kind, Code: "request_unconfirmed", SubmissionUncertain: true}
	}
	if response.Body == nil {
		return Response{}, &Error{Kind: "invalid_response", Code: "response_unconfirmed", HTTPStatus: response.StatusCode, SubmissionUncertain: true}
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4*1024*1024+1))
	if err != nil || len(raw) > 4*1024*1024 {
		return Response{}, &Error{Kind: "invalid_response", Code: "response_unconfirmed", HTTPStatus: response.StatusCode, SubmissionUncertain: true}
	}
	if response.StatusCode != http.StatusOK {
		kind := "upstream"
		if response.StatusCode == 401 || response.StatusCode == 403 {
			kind = "authentication"
		}
		return Response{}, &Error{Kind: kind, Code: "request_rejected", HTTPStatus: response.StatusCode, SubmissionUncertain: response.StatusCode >= 500 || response.StatusCode == 408}
	}
	parsed, err := decode(raw)
	if err != nil {
		return Response{}, &Error{Kind: "invalid_response", Code: "response_unconfirmed", HTTPStatus: 200, SubmissionUncertain: true}
	}
	parsed.FetchedAt = time.Now().UTC().Format(time.RFC3339)
	return parsed, nil
}

func decode(raw []byte) (Response, error) {
	if !utf8.Valid(raw) {
		return Response{}, problem("invalid_response", "invalid_utf8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var document struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Index        int    `json:"index"`
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Role      string          `json:"role"`
				Content   *string         `json:"content"`
				Refusal   *string         `json:"refusal"`
				ToolCalls json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage *struct {
			Input  json.Number `json:"prompt_tokens"`
			Output json.Number `json:"completion_tokens"`
			Total  json.Number `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := decoder.Decode(&document); err != nil {
		return Response{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return Response{}, problem("invalid_response", "trailing_json")
	}
	if len(document.Error) > 0 && string(document.Error) != "null" {
		return Response{}, problem("invalid_response", "embedded_error")
	}
	if len(document.Choices) != 1 || document.ID == "" || len(document.ID) > 256 || len(document.Model) > 256 {
		return Response{}, problem("invalid_response", "invalid_result")
	}
	choice := document.Choices[0]
	if choice.Message.Role != "assistant" || choice.Message.Content == nil && choice.Message.Refusal == nil {
		return Response{}, problem("invalid_response", "invalid_message")
	}
	result := Response{ID: document.ID, Model: document.Model, FinishReason: choice.FinishReason}
	if choice.Message.Content != nil {
		result.Text = *choice.Message.Content
	}
	if choice.Message.Refusal != nil {
		result.Refusal = *choice.Message.Refusal
	}
	calls := strings.TrimSpace(string(choice.Message.ToolCalls))
	noCalls := calls == "" || calls == "null" || calls == "[]"
	result.Complete = choice.FinishReason == "stop" && noCalls && result.Refusal == "" && strings.TrimSpace(result.Text) != ""
	if document.Usage != nil && validUsage(document.Usage.Input) && validUsage(document.Usage.Output) && validUsage(document.Usage.Total) {
		result.UsageKnown = true
		result.Usage = Usage{document.Usage.Input, document.Usage.Output, document.Usage.Total}
	}
	return result, nil
}

func validUsage(value json.Number) bool {
	if value == "" || len(value) > 15 {
		return false
	}
	for _, digit := range string(value) {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	_, err := value.Int64()
	return err == nil
}
