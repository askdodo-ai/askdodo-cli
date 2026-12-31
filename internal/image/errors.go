package image

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Error contains only locally defined labels or allowlisted protocol values.
// Error messages, response bodies, URLs and underlying transport errors are never
// retained because they can include credentials or other untrusted content.
type Error struct {
	Kind                string
	Code                string
	Param               string
	HTTPStatus          int
	RetryAfterSeconds   int
	Operation           string
	JobID               string
	Terminal            bool
	SubmissionUncertain bool
}

func (err *Error) Error() string {
	if err.Operation != "" {
		return err.jobMessage()
	}
	switch err.Kind {
	case "invalid_request":
		switch err.Param {
		case "input":
			return "Only one text-to-image output without source media is supported."
		case "prompt":
			return "A valid nonblank private prompt within the model limit is required."
		case "model":
			return "An exact public model ID is required."
		case "resolution":
			return "A supported image resolution is required."
		}
		return "The image operation service rejected the request parameters."
	case "authentication":
		return "The image operation requires a valid AskDodo API key."
	case "permission":
		return "API access is not enabled for this account."
	case "not_found":
		return "The requested model or specification was not found."
	case "rate_limit":
		return "The image operation request limit was reached."
	case "unavailable":
		return "The image operation service is temporarily unavailable."
	case "invalid_response":
		return "The image operation service returned an invalid or unsupported response."
	case "canceled":
		return "The image operation request was canceled."
	default:
		return "The image operation request could not be completed."
	}
}

func invalidRequest(param string) *Error {
	return &Error{Kind: "invalid_request", Code: "invalid_request", Param: param}
}

func transportError(ctx context.Context, err error) *Error {
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return &Error{Kind: "canceled", Code: "request_canceled"}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: "network", Code: "request_timeout"}
	}
	return &Error{Kind: "network", Code: "network_error"}
}

func responseError(status int, header http.Header, body []byte, now time.Time) *Error {
	result := &Error{HTTPStatus: status, Kind: "network", Code: "http_error"}
	switch {
	case status == 400 || status == 413 || status == 422:
		result.Kind = "invalid_request"
	case status == 401:
		result.Kind = "authentication"
	case status == 403:
		result.Kind = "permission"
	case status == 404:
		result.Kind = "not_found"
	case status == 402:
		result.Kind = "payment"
	case status == 409:
		result.Kind = "conflict"
	case status == 429:
		result.Kind = "rate_limit"
	case status >= 500:
		result.Kind = "unavailable"
	}
	var envelope struct {
		Error struct {
			Code  string `json:"code"`
			Param string `json:"param"`
		} `json:"error"`
	}
	// Decoding is best effort for errors. Only recognized literal values are copied.
	if json.Unmarshal(body, &envelope) == nil {
		if allowedCode(envelope.Error.Code) {
			result.Code = envelope.Error.Code
		}
		switch envelope.Error.Param {
		case "model", "resolution", "prompt", "n", "size", "response_format":
			result.Param = envelope.Error.Param
		}
	}
	result.RetryAfterSeconds = retryAfter(header.Get("Retry-After"), now)
	return result
}

func allowedCode(code string) bool {
	switch code {
	case "invalid_api_key", "permission_denied", "model_not_found", "invalid_request_error",
		"not_found", "request_too_large", "request_timeout", "rate_limit_exceeded",
		"error_budget_exceeded", "upstream_busy", "internal_error", "unsupported_media",
		"idempotency_conflict", "create_deadline_exceeded", "generation_timeout",
		"content_policy_violation", "input_fetch_failed", "insufficient_credits",
		"api_key_spend_limit_exceeded", "generation_failed", "media_expired":
		return true
	}
	return false
}

func retryAfter(raw string, now time.Time) int {
	if len(raw) > 128 {
		return 0
	}
	if seconds, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
		if seconds >= 0 && seconds <= 86400 {
			return seconds
		}
		return 0
	}
	if deadline, err := http.ParseTime(raw); err == nil {
		delay := deadline.Sub(now)
		if delay > 0 && delay <= 24*time.Hour {
			return int((delay + time.Second - 1) / time.Second)
		}
	}
	return 0
}

func (err *Error) jobMessage() string {
	if err.Operation == "estimate" {
		if err.Kind == "quote_required" {
			return "No unique exact public image estimate is available for this one-output text-only configuration."
		}
		return "The public image catalog could not be interpreted safely."
	}
	switch err.Kind {
	case "invalid_request":
		return "The image request or saved identity is invalid."
	case "authentication":
		return "This image operation requires a valid AskDodo API key."
	case "permission":
		return "API access is not enabled for this account."
	case "payment":
		return "The balance or API key spend limit does not permit this request."
	case "conflict":
		return "The saved task identity conflicts with an existing request. Do not resubmit."
	case "not_found":
		return "The saved image task or specification was not found. Do not create a replacement automatically."
	case "rate_limit":
		return "The image request limit was reached. Preserve the saved task identity."
	case "unavailable":
		return "The image service is temporarily unavailable. Preserve the saved task identity."
	case "expired":
		return "The saved image output has expired. No replacement job was submitted."
	case "local":
		return "The local image operation could not be completed safely."
	case "canceled":
		return "The image operation was canceled. Preserve the saved task identity."
	default:
		return "The image operation could not be completed safely. Preserve the saved task identity."
	}
}

func unpriced(code string) *Error {
	return &Error{Kind: "quote_required", Code: code, Operation: "estimate"}
}
func invalidCatalog() *Error {
	return &Error{Kind: "invalid_response", Code: "invalid_catalog", Operation: "estimate"}
}
