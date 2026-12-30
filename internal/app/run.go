// Package app connects commands, catalog reads, evaluation, and output streams.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/output"
)

// Version is supplied by the thin executable entry point.
var Version = "0.1.0"

type commandError struct {
	code          int
	message, hint string
}

func (e *commandError) Error() string { return e.message }

func failure(stderr io.Writer, code int, message, hint string) int {
	_ = json.NewEncoder(stderr).Encode(map[string]any{"code": code, "message": message, "hint": hint})
	return code
}

// Run owns process-independent command execution and returns the CLI exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"askdodo"}
	}
	if err := commands.ValidateRaw(args[1:]); err != nil {
		return failure(stderr, 2, err.Error(), "Run askdodo --help or the relevant subcommand with --help.")
	}
	resultCode := 0
	root := commands.New(Version, stdout, stderr, func(ctx context.Context, inv commands.Invocation) error {
		rows, metadata, err := catalog.Load(ctx, inv.Options.Type, inv.CatalogFile, inv.CatalogSource, inv.CatalogFetchedAt)
		if err != nil {
			code := 5
			hint := "Retry the public catalog or explicitly select a timestamped --catalog-file."
			var inputErr *catalog.InputError
			if errors.As(err, &inputErr) {
				code = 2
				hint = "Keep the snapshot's original source and timestamp."
			}
			return &commandError{code, err.Error(), hint}
		}
		payload, code, err := catalog.Evaluate(inv.Options, rows)
		if err != nil {
			if code == 0 {
				code = 5
			}
			return &commandError{code, err.Error(), "Check the exact model ID, parameters, and catalog structure."}
		}
		payload["schema_version"] = 1
		payload["submitted"] = false
		for key, value := range metadata {
			payload[key] = value
		}
		results, ok := payload["results"].([]map[string]any)
		if !ok {
			return &commandError{5, "Catalog results could not be processed", "Check the catalog structure."}
		}
		completelyMissing := len(results) == 0
		if len(results) > 0 {
			completelyMissing = true
			for _, row := range results {
				if row["status"] != "missing" && row["status"] != "ambiguous" {
					completelyMissing = false
					break
				}
			}
		}
		if completelyMissing {
			if code == 0 {
				code = 3
			}
			return &commandError{code, "No catalog results match this query", "Check the exact model ID, type, and filters."}
		}
		if inv.JSON {
			encoded, err := json.Marshal(normalizeNumbers(payload))
			if err != nil {
				return &commandError{5, "Catalog output is not valid JSON", "Check the catalog structure."}
			}
			if _, err = fmt.Fprintln(stdout, string(encoded)); err != nil {
				return &commandError{5, "Cannot write command output", err.Error()}
			}
		} else {
			if _, err := fmt.Fprintln(stdout, output.Render(payload)); err != nil {
				return &commandError{5, "Cannot write command output", err.Error()}
			}
		}
		resultCode = code
		return nil
	})
	if err := root.Run(ctx, args); err != nil {
		if errors.Is(err, commands.ErrDisplayed) {
			return 0
		}
		var commandErr *commandError
		if errors.As(err, &commandErr) {
			return failure(stderr, commandErr.code, commandErr.message, commandErr.hint)
		}
		return failure(stderr, 2, err.Error(), "Run askdodo --help or the relevant subcommand with --help.")
	}
	return resultCode
}

// JSON decimals in original catalog detail rows match Python Decimal serialization:
// integer tokens remain JSON numbers, while fractional/exponent tokens become strings.
func normalizeNumbers(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if strings.ContainsAny(string(typed), ".eE") {
			return string(typed)
		}
		return typed
	case map[string]any:
		result := map[string]any{}
		for key, item := range typed {
			result[key] = normalizeNumbers(item)
		}
		return result
	case []map[string]any:
		result := make([]any, len(typed))
		for i, item := range typed {
			result[i] = normalizeNumbers(item)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for i, item := range typed {
			result[i] = normalizeNumbers(item)
		}
		return result
	default:
		return value
	}
}
