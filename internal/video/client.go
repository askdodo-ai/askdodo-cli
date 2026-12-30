package video

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/version"
)

const maxResponseBytes = 1024 * 1024

// Client has a fixed production destination and never follows redirects or retries.
// Transport can be supplied for host-level network policy or offline verification;
// it does not change the destination or expose response data to the caller.
type Client struct {
	Transport http.RoundTripper
	Timeout   time.Duration
}

// NewClient returns a client bounded to a 30-second request timeout.
func NewClient() *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Client{Transport: transport, Timeout: 30 * time.Second}
}

// Quote sends one minimal request. It never creates a job, uploads source media,
// locks a future price, or retains the API key in the result or returned errors.
func (client *Client) Quote(ctx context.Context, key string, request Request) (Response, error) {
	if err := ValidateRequest(request); err != nil {
		return Response{}, err
	}
	if !validKey(key) {
		return Response{}, &Error{Kind: "authentication", Code: "missing_or_invalid_api_key"}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return Response{}, invalidRequest("")
	}
	outgoing, err := http.NewRequestWithContext(ctx, http.MethodPost, Endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, &Error{Kind: "network", Code: "request_creation_failed"}
	}
	outgoing.Header.Set("Authorization", "Bearer "+key)
	outgoing.Header.Set("Content-Type", "application/json")
	outgoing.Header.Set("Accept", "application/json")
	outgoing.Header.Set("User-Agent", version.UserAgent())
	timeout := client.Timeout
	if timeout <= 0 || timeout > time.Minute {
		timeout = 30 * time.Second
	}
	transport := client.Transport
	if transport == nil {
		direct := http.DefaultTransport.(*http.Transport).Clone()
		direct.Proxy = nil
		transport = direct
	}
	httpClient := &http.Client{Transport: transport, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := httpClient.Do(outgoing)
	if err != nil {
		return Response{}, transportError(ctx, err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return Response{}, transportError(ctx, err)
	}
	if len(payload) > maxResponseBytes {
		return Response{}, invalidQuote()
	}
	now := time.Now().UTC()
	if response.StatusCode != http.StatusOK {
		return Response{}, responseError(response.StatusCode, response.Header, payload, now)
	}
	raw, err := decodeQuote(payload)
	if err != nil {
		return Response{}, err
	}
	usd, credits, err := quoteAmount(raw)
	if err != nil {
		return Response{}, err
	}
	return Response{QuoteUSD: usd, Credits: credits, FetchedAt: now.Format(time.RFC3339)}, nil
}

// decodeQuote rejects conflicting top-level fields and trailing JSON documents.
// Other fields can be added by the service without becoming public client output.
func decodeQuote(payload []byte) (json.Number, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return "", invalidQuote()
	}
	seen := map[string]bool{}
	var quote json.Number
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return "", invalidQuote()
		}
		seen[key] = true
		var value any
		if err := decoder.Decode(&value); err != nil {
			return "", invalidQuote()
		}
		if key == "error" {
			return "", invalidQuote()
		}
		if key == "quote" {
			number, ok := value.(json.Number)
			if !ok {
				return "", invalidQuote()
			}
			quote = number
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') || quote == "" {
		return "", invalidQuote()
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return "", invalidQuote()
	}
	return quote, nil
}
