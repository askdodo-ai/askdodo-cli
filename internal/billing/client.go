package billing

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/version"
)

const maxResponseBytes = 8 * 1024 * 1024

type Client struct {
	Transport http.RoundTripper
	Timeout   time.Duration
}

func NewClient() *Client { return &Client{Timeout: 30 * time.Second} }

// List reads one page only. It never expands a selection or fetches request details.
func (client *Client) List(ctx context.Context, key string, filter Filter) (map[string]any, error) {
	normalized, err := NormalizeFilter(filter, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	raw, err := client.read(ctx, key, Endpoint, query(normalized, true))
	if err != nil {
		return nil, err
	}
	result, err := parseList(raw, normalized)
	if err != nil {
		return nil, err
	}
	addMetadata(result, Endpoint)
	return result, nil
}
func (client *Client) Show(ctx context.Context, key, requestID string) (map[string]any, error) {
	id, err := NormalizeRequestID(requestID)
	if err != nil {
		return nil, err
	}
	raw, err := client.read(ctx, key, Endpoint+"/"+id, nil)
	if err != nil {
		return nil, err
	}
	result, err := parseShow(raw, id)
	if err != nil {
		return nil, err
	}
	addMetadata(result, Endpoint+"/{request_id}")
	return result, nil
}
func (client *Client) Summary(ctx context.Context, key string, filter Filter) (map[string]any, error) {
	if filter.Cursor != "" {
		return nil, invalidOptions()
	}
	normalized, err := NormalizeFilter(filter, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	raw, err := client.read(ctx, key, Endpoint+"/summary", query(normalized, false))
	if err != nil {
		return nil, err
	}
	result, err := parseSummary(raw, normalized)
	if err != nil {
		return nil, err
	}
	addMetadata(result, Endpoint+"/summary")
	return result, nil
}
func query(filter Filter, paging bool) url.Values {
	values := url.Values{"from": {filter.From}, "to": {filter.To}}
	if filter.Model != "" {
		values.Set("model", filter.Model)
	}
	if filter.Type != "" {
		values.Set("type", filter.Type)
	}
	if filter.Status != "" {
		values.Set("status", filter.Status)
	}
	if paging {
		values.Set("limit", intString(filter.Limit))
		if filter.Cursor != "" {
			values.Set("cursor", filter.Cursor)
		}
	}
	return values
}
func addMetadata(result map[string]any, source string) {
	result["source"] = source
	result["fetched_at"] = time.Now().UTC().Format(time.RFC3339)
	result["scope"] = "calling_api_key"
}
func (client *Client) read(ctx context.Context, key, endpoint string, values url.Values) ([]byte, error) {
	if !validKey(key) {
		return nil, &Error{Kind: "authentication", Code: "missing_or_invalid_api_key"}
	}
	if len(values) > 0 {
		endpoint += "?" + values.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, invalidOptions()
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", version.UserAgent())
	request.Close = true
	transport := client.Transport
	if transport == nil {
		transport = &http.Transport{
			Proxy: nil, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: 10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second, DisableKeepAlives: true, ForceAttemptHTTP2: false,
		}
	} else if standard, ok := transport.(*http.Transport); ok {
		copy := standard.Clone()
		copy.Proxy = nil
		copy.DisableKeepAlives = true
		transport = copy
	}
	timeout := client.Timeout
	if timeout <= 0 || timeout > time.Minute {
		timeout = 30 * time.Second
	}
	httpClient := &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := httpClient.Do(request)
	if err != nil {
		return nil, networkError(ctx, err)
	}
	if response.Body == nil {
		return nil, invalidResponse()
	}
	defer response.Body.Close()
	if standard, ok := transport.(*http.Transport); ok {
		defer standard.CloseIdleConnections()
	}
	if response.StatusCode != http.StatusOK {
		return nil, statusError(response.StatusCode, response.Header)
	}
	if response.ContentLength > maxResponseBytes {
		return nil, invalidResponse()
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return nil, networkError(ctx, err)
	}
	if len(raw) > maxResponseBytes {
		return nil, invalidResponse()
	}
	return raw, nil
}
func validKey(key string) bool {
	if key == "" || len(key) > 4096 || strings.TrimSpace(key) != key {
		return false
	}
	for _, r := range key {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}
