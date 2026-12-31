package billing

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Error deliberately excludes raw URLs, bodies, headers and transport errors.
type Error struct {
	Kind, Code                    string
	HTTPStatus, RetryAfterSeconds int
}

func (problem *Error) Error() string {
	switch problem.Kind {
	case "invalid_request":
		return "The usage filter or request ID is invalid. Resume a cursor with its original explicit time window."
	case "authentication":
		return "A valid AskDodo API key is required for calling-key usage."
	case "permission":
		return "API access is not enabled for this account."
	case "not_found":
		return "The request is not visible to this API key. This does not prove that no charge occurred."
	case "rate_limit":
		return "The calling-key usage read limit was reached. No automatic retry was attempted."
	case "unavailable":
		return "The usage service is temporarily unavailable. No automatic retry was attempted."
	case "invalid_response":
		return "The usage response could not be interpreted safely; amounts remain unconfirmed."
	case "canceled":
		return "The usage read was canceled."
	default:
		return "The usage read could not be completed; billing remains unconfirmed."
	}
}
func invalidOptions() *Error { return &Error{Kind: "invalid_request", Code: "invalid_usage_options"} }
func invalidResponse() *Error {
	return &Error{Kind: "invalid_response", Code: "invalid_usage_response"}
}
func networkError(ctx context.Context, err error) *Error {
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return &Error{Kind: "canceled", Code: "request_canceled"}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: "network", Code: "request_timeout"}
	}
	return &Error{Kind: "network", Code: "network_error"}
}
func statusError(status int, header http.Header) *Error {
	result := &Error{Kind: "network", Code: "http_error", HTTPStatus: status}
	switch {
	case status == 400:
		result.Kind = "invalid_request"
		result.Code = "invalid_request_error"
	case status == 401:
		result.Kind = "authentication"
		result.Code = "invalid_api_key"
	case status == 403:
		result.Kind = "permission"
		result.Code = "permission_denied"
	case status == 404:
		result.Kind = "not_found"
		result.Code = "not_found"
	case status == 429:
		result.Kind = "rate_limit"
		result.Code = "rate_limit_exceeded"
	case status >= 500:
		result.Kind = "unavailable"
		result.Code = "upstream_busy"
	}
	value := header.Get("Retry-After")
	if len(value) <= 128 {
		if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && seconds >= 0 && seconds <= 86400 {
			result.RetryAfterSeconds = seconds
		} else if deadline, err := http.ParseTime(value); err == nil {
			delay := time.Until(deadline)
			if delay > 0 && delay <= 24*time.Hour {
				result.RetryAfterSeconds = int((delay + time.Second - 1) / time.Second)
			}
		}
	}
	return result
}
