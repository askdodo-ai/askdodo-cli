package speech

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/requestid"
	"github.com/askdodo-ai/askdodo-cli/internal/version"
)

const maxAudioBytes = 64 * 1024 * 1024

// Speak makes one synchronous paid request. Callers own the budget/confirmation
// gate. A failed or interrupted request must never be retried automatically.
func (client *Client) Speak(ctx context.Context, key string, plan Plan, input string, output *Output) (result Response, executeErr error) {
	if !plan.unchanged() || plan.digest != sha256.Sum256([]byte(input)) || !modelPattern.MatchString(plan.Model) {
		return Response{}, invalid("estimate_changed")
	}
	if output == nil || output.closed || output.published || output.file == nil {
		return Response{}, outputError()
	}
	if key == "" || len(key) > 16*1024 {
		return Response{}, invalid("invalid_credential")
	}
	for _, char := range key {
		if char < '!' || char > '~' {
			return Response{}, invalid("invalid_credential")
		}
	}
	if ctx.Err() != nil {
		return Response{}, invalid("request_canceled_before_submission")
	}
	body, _ := json.Marshal(struct {
		Model  string `json:"model"`
		Input  string `json:"input"`
		Voice  string `json:"voice"`
		Format string `json:"response_format"`
	}{plan.Model, input, plan.Voice, plan.Format})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, Endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, invalid("invalid_request")
	}
	request.Close = true
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", audioMIME(plan.Format))
	request.Header.Set("User-Agent", version.UserAgent())
	transport := client.Transport
	if transport == nil {
		network := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 180 * time.Second, DisableCompression: true, DisableKeepAlives: true, ForceAttemptHTTP2: false}
		transport = network
		defer network.CloseIdleConnections()
	}
	httpClient := &http.Client{Transport: transport, Timeout: 180 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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
		return Response{}, uncertain("request_failed")
	}
	if response.Body == nil {
		return Response{}, uncertain("missing_audio_body")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Response{}, statusError(response.StatusCode)
	}
	if response.ContentLength > maxAudioBytes || !matchingType(response.Header.Get("Content-Type"), plan.Format) || (response.Header.Get("Content-Encoding") != "" && response.Header.Get("Content-Encoding") != "identity") {
		return Response{}, uncertain("invalid_audio_response")
	}
	audio, err := io.ReadAll(io.LimitReader(response.Body, maxAudioBytes+1))
	if err != nil || len(audio) == 0 || len(audio) > maxAudioBytes || (response.ContentLength >= 0 && response.ContentLength != int64(len(audio))) {
		return Response{}, uncertain("incomplete_audio")
	}
	if !validAudio(audio, plan.Format) {
		return Response{}, uncertain("invalid_audio")
	}
	if err := output.publish(audio); err != nil {
		failure := outputError()
		failure.SubmissionUncertain = true
		return Response{}, failure
	}
	return Response{Path: output.path, Bytes: int64(len(audio)), FetchedAt: time.Now().UTC().Format(time.RFC3339)}, nil
}

func statusError(status int) *Error {
	failure := uncertain("http_failure")
	failure.HTTPStatus = status
	switch status {
	case 401:
		failure.Kind = "authentication"
	case 403:
		failure.Kind = "permission"
	case 429:
		failure.Kind = "rate_limit"
	}
	return failure
}

func audioMIME(format string) string {
	switch format {
	case "wav":
		return "audio/wav"
	case "mp3":
		return "audio/mpeg"
	case "flac":
		return "audio/flac"
	}
	return "application/octet-stream"
}
func matchingType(header, format string) bool {
	contentType, _, err := mime.ParseMediaType(header)
	if err != nil {
		return false
	}
	contentType = strings.ToLower(contentType)
	switch format {
	case "wav":
		return contentType == "audio/wav" || contentType == "audio/x-wav" || contentType == "audio/wave" || contentType == "audio/vnd.wave"
	case "mp3":
		return contentType == "audio/mpeg" || contentType == "audio/mp3"
	case "flac":
		return contentType == "audio/flac" || contentType == "audio/x-flac"
	}
	return false
}
