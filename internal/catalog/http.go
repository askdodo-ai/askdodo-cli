package catalog

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/version"
)

const catalogURL = "https://gateway.askdodo.com/v1/api-models"

func loadHTTP(ctx context.Context, modelType string) ([]Object, map[string]any, error) {
	kinds := []string{modelType}
	if modelType == "all" {
		kinds = []string{"text", "video"}
	}
	// A dedicated transport ignores environment proxy URLs and their credentials.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return fmt.Errorf("catalog redirects are not accepted")
	}}
	rows := make([]Object, 0)
	sources := make([]string, 0, len(kinds))
	times := map[string]any{}
	for _, kind := range kinds {
		if kind != "text" && kind != "video" && kind != "image" && kind != "audio" {
			return nil, nil, fmt.Errorf("unsupported model type")
		}
		url := catalogURL + "?type=" + kind
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", version.UserAgent())
		response, err := client.Do(req)
		if err != nil {
			return nil, nil, fmt.Errorf("public catalog request failed: %w", err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(response.Body, maxCatalogBytes+1))
		response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return nil, nil, fmt.Errorf("public catalog request failed: HTTP %d", response.StatusCode)
		}
		if readErr != nil {
			return nil, nil, fmt.Errorf("public catalog response failed: %w", readErr)
		}
		if len(raw) > maxCatalogBytes {
			return nil, nil, fmt.Errorf("catalog exceeds the 16 MiB limit")
		}
		document, err := decodeCatalog(raw)
		if err != nil {
			return nil, nil, err
		}
		selected, err := catalogRows(document)
		if err != nil {
			return nil, nil, err
		}
		rows = append(rows, selected...)
		sources = append(sources, url)
		times[kind] = time.Now().UTC().Format(time.RFC3339)
	}
	metadata := map[string]any{"offline": false}
	if len(kinds) == 1 {
		metadata["source"] = sources[0]
		metadata["fetched_at"] = times[kinds[0]]
	} else {
		metadata["source"] = sources
		metadata["fetched_at"] = times
	}
	return rows, metadata, nil
}
