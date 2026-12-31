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
	"github.com/askdodo-ai/askdodo-cli/internal/version"
)

type commandError struct {
	code          int
	message, hint string
}

func (e *commandError) Error() string { return e.message }

func failure(stderr io.Writer, code int, message, hint string) int {
	_ = json.NewEncoder(stderr).Encode(map[string]any{
		"code":    code,
		"message": message,
		"hint":    hint,
	})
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
	handler := func(ctx context.Context, inv commands.Invocation) error {
		var err error
		resultCode, err = execute(ctx, inv, stdout)
		return err
	}
	root := commands.New(version.Version, stdout, stderr, handler)
	if err := root.Run(ctx, args); err != nil {
		return handleError(stderr, err)
	}
	return resultCode
}

func handleError(stderr io.Writer, err error) int {
	if errors.Is(err, commands.ErrDisplayed) {
		return 0
	}
	var commandErr *commandError
	if errors.As(err, &commandErr) {
		return failure(stderr, commandErr.code, commandErr.message, commandErr.hint)
	}
	return failure(stderr, 2, err.Error(), "Run askdodo --help or the relevant subcommand with --help.")
}

func execute(ctx context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	if inv.Batch != nil {
		return executeBatch(ctx, inv, stdout)
	}
	if inv.Config != nil {
		return executeConfig(ctx, inv, stdout)
	}
	if inv.Doctor != nil {
		return executeDoctor(ctx, inv, stdout)
	}
	if inv.Completion != nil {
		return executeCompletion(ctx, inv, stdout)
	}
	if inv.MediaInput != nil {
		return executeMediaCatalog(ctx, inv, stdout)
	}
	if inv.Usage != nil {
		return executeUsage(ctx, inv, stdout)
	}
	if inv.Modality != nil {
		return executeModality(ctx, inv, stdout)
	}
	if inv.ImageJob != nil {
		return executeImageJob(ctx, inv, stdout)
	}
	if inv.Generate != nil {
		return executeGenerate(ctx, inv, stdout)
	}
	if inv.Job != nil {
		return executeJob(ctx, inv, stdout)
	}
	if inv.Quote != nil {
		return executeQuote(ctx, inv, stdout)
	}
	rows, metadata, err := catalog.Load(ctx, inv.Options.Type, inv.CatalogFile, inv.CatalogSource, inv.CatalogFetchedAt)
	if err != nil {
		var inputErr *catalog.InputError
		if errors.As(err, &inputErr) {
			return 2, &commandError{2, err.Error(), "Keep the snapshot's original source and timestamp."}
		}
		return 5, &commandError{5, err.Error(), "Retry the public catalog or explicitly select a timestamped --catalog-file."}
	}
	payload, code, err := catalog.Evaluate(inv.Options, rows)
	if err != nil {
		if code == 0 {
			code = 5
		}
		return code, &commandError{code, err.Error(), "Check the exact model ID, parameters, and catalog structure."}
	}
	payload["schema_version"] = 1
	payload["submitted"] = false
	for key, value := range metadata {
		payload[key] = value
	}
	results, ok := payload["results"].([]map[string]any)
	if !ok {
		return 5, &commandError{5, "Catalog results could not be processed", "Check the catalog structure."}
	}
	if noResults(results) {
		if code == 0 {
			code = 3
		}
		return code, &commandError{code, "No catalog results match this query", "Check the exact model ID, type, and filters."}
	}
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "Cannot write command output", err.Error()}
	}
	return code, nil
}

func noResults(results []map[string]any) bool {
	for _, row := range results {
		if row["status"] != "missing" && row["status"] != "ambiguous" {
			return false
		}
	}
	return true
}

func writeResult(stdout io.Writer, payload map[string]any, jsonOutput bool) error {
	var rendered string
	if jsonOutput {
		encoded, err := json.Marshal(normalizeNumbers(payload))
		if err != nil {
			return fmt.Errorf("catalog output is not valid JSON: %w", err)
		}
		rendered = string(encoded)
	} else {
		rendered = output.Render(payload)
	}
	_, err := fmt.Fprintln(stdout, rendered)
	return err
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
