package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

const maxCatalogBytes = 16 * 1024 * 1024

// InputError reports an invalid combination of explicit command options.
type InputError struct{ Message string }

func (err *InputError) Error() string { return err.Message }

// Load reads an explicitly chosen snapshot or the fixed public HTTPS catalogs.
// No credentials, writable cache, or implicit offline fallback are used.
func Load(ctx context.Context, modelType, path, source, fetchedAt string) ([]Object, map[string]any, error) {
	if path != "" {
		return loadSnapshot(path, source, fetchedAt)
	}
	if source != "" || fetchedAt != "" {
		return nil, nil, &InputError{"--catalog-source and --catalog-fetched-at require --catalog-file"}
	}
	return loadHTTP(ctx, modelType)
}

func decodeCatalog(raw []byte) (any, error) {
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("catalog is not valid UTF-8 JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("catalog is not valid JSON: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("catalog must contain exactly one JSON document")
	}
	return document, nil
}

func catalogRows(document any) ([]Object, error) {
	var values []any
	switch value := document.(type) {
	case []any:
		values = value
	case map[string]any:
		if nested, ok := value["catalog"].(map[string]any); ok {
			return catalogRows(nested)
		}
		if data, ok := value["data"].([]any); ok {
			values = data
		} else if selected, ok := value["selected"].([]any); ok {
			for _, candidate := range selected {
				item, ok := candidate.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("snapshot selected rows must be objects")
				}
				if matched, exists := item["matched"]; exists {
					matches, ok := matched.([]any)
					if !ok {
						return nil, fmt.Errorf("snapshot matched field must be a list")
					}
					values = append(values, matches...)
				} else {
					values = append(values, item)
				}
			}
		} else {
			return nil, fmt.Errorf("catalog must contain a data list")
		}
	default:
		return nil, fmt.Errorf("catalog must contain a data list")
	}
	rows := make([]Object, 0, len(values))
	for _, value := range values {
		row, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("every catalog row must be an object")
		}
		id, ok := row["id"].(string)
		if !ok || id == "" {
			return nil, fmt.Errorf("every catalog row must have a nonempty string id")
		}
		rows = append(rows, row)
	}
	return rows, nil
}
