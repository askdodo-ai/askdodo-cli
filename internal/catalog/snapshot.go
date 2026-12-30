package catalog

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func loadSnapshot(path, source, fetchedAt string) ([]Object, map[string]any, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read the explicitly selected snapshot: %w", err)
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxCatalogBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read snapshot: %w", err)
	}
	if len(raw) > maxCatalogBytes {
		return nil, nil, fmt.Errorf("snapshot exceeds the 16 MiB limit")
	}
	document, err := decodeCatalog(raw)
	if err != nil {
		return nil, nil, err
	}
	metadata, _ := document.(map[string]any)
	if value, exists := metadata["source"]; exists && value != nil {
		if _, ok := value.(string); !ok {
			return nil, nil, fmt.Errorf("snapshot source must be a string")
		}
	}
	originalSource, _ := metadata["source"].(string)
	var originalTime string
	for _, key := range []string{"fetched_at", "observed_utc", "fetched_utc"} {
		if value, exists := metadata[key]; exists && value != nil {
			if _, ok := value.(string); !ok {
				return nil, nil, fmt.Errorf("snapshot timestamp must be a string")
			}
		}
		if value, ok := metadata[key].(string); ok && value != "" {
			originalTime = value
			break
		}
	}
	if source != "" && originalSource != "" && source != originalSource {
		return nil, nil, &InputError{"--catalog-source cannot override the snapshot's original source"}
	}
	if fetchedAt != "" && originalTime != "" && fetchedAt != originalTime {
		return nil, nil, &InputError{"--catalog-fetched-at cannot override the snapshot's original timestamp"}
	}
	if originalSource == "" {
		originalSource = source
	}
	if strings.TrimSpace(originalSource) == "" {
		return nil, nil, fmt.Errorf("offline snapshots require source metadata or --catalog-source")
	}
	if originalTime == "" {
		originalTime = fetchedAt
	}
	if !validTimestamp(originalTime) {
		return nil, nil, fmt.Errorf("snapshot timestamp must be ISO 8601 with a timezone")
	}
	rows, err := catalogRows(document)
	if err != nil {
		return nil, nil, err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, err
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		absolute = resolved
	}
	return rows, map[string]any{"source": originalSource, "fetched_at": originalTime, "offline": true, "catalog_file": absolute}, nil
}

func validTimestamp(value string) bool {
	if value == "" {
		return false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-0700", "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02T15:04Z07:00"} {
		if _, err := time.Parse(layout, value); err == nil {
			return true
		}
	}
	return false
}
