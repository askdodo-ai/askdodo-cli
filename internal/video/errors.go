package video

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
	Kind              string
	Code              string
	Param             string
	HTTPStatus        int
	RetryAfterSeconds int
}

func (err *Error) Error() string {
	switch err.Kind {
	case "invalid_request":
		switch err.Param {
		case "input":
			return "Only text-to-video quotes without source media are supported."
		case "duration":
			return "Quote duration must be an integer from 1 to 60 seconds."
		case "model":
			return "An exact public model ID is required."
		case "resolution":
			return "A supported video resolution is required."
		}
		return "The quote service rejected the request parameters."
	case "authentication":
		return "The quote requires a valid AskDodo API key."
	case "permission":
		return "API access is not enabled for this account."
	case "not_found":
		return "The requested model or specification was not found."
	case "rate_limit":
		return "The quote request limit was reached."
	case "unavailable":
		return "The quote service is temporarily unavailable."
	case "invalid_response":
		return "The quote service returned an invalid or unsupported response."
	case "canceled":
		return "The quote request was canceled."
	default:
		return "The quote request could not be completed."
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
		case "model", "resolution", "duration", "input":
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
		"error_budget_exceeded", "upstream_busy", "internal_error", "unsupported_media":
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
