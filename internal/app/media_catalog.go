package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
)

// executeMediaCatalog counts one private TTS text input locally. Its network path
// is the anonymous catalog reader only; it never loads or forwards credentials.
func executeMediaCatalog(ctx context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	if inv.MediaInput == nil || inv.Options.Type != "audio" {
		return 2, &commandError{2, "Audio pricing requires a private local text source.", "Use --text-file or --text-stdin; this path never uploads text."}
	}
	input, err := readLocalInput(ctx, inv.MediaInput.File, inv.MediaInput.Stdin)
	if err != nil {
		return 2, &commandError{2, "The private text could not be read safely.", "Provide one readable UTF-8 text source of at most 1 MiB."}
	}
	if !utf8.ValidString(input) || strings.TrimSpace(input) == "" {
		return 2, &commandError{2, "Audio pricing requires valid nonblank UTF-8 text.", "No text was uploaded and no credentials were read."}
	}
	rows, metadata, err := catalog.Load(ctx, inv.Options.Type, inv.CatalogFile, inv.CatalogSource, inv.CatalogFetchedAt)
	if err != nil {
		var selected *catalog.InputError
		if errors.As(err, &selected) {
			return 2, &commandError{2, selected.Error(), "Keep the snapshot original source and timestamp."}
		}
		return 5, &commandError{5, "The selected audio catalog could not be read.", "Retry the anonymous read or explicitly select a timestamped snapshot."}
	}
	opts := inv.Options
	opts.SpeechInput = input
	payload, code, err := catalog.Evaluate(opts, rows)
	if err != nil {
		return code, &commandError{code, err.Error(), "Check the exact text-to-speech IDs and workload; no private text was uploaded."}
	}
	payload["schema_version"] = 1
	payload["submitted"] = false
	payload["input_uploaded"] = false
	payload["credential_accessed"] = false
	for key, value := range metadata {
		payload[key] = value
	}
	results, ok := payload["results"].([]map[string]any)
	if !ok {
		return 5, &commandError{5, "Audio pricing results could not be interpreted.", "No paid request was sent."}
	}
	if noResults(results) {
		return code, &commandError{code, "No audio estimate could be obtained for these exact IDs.", "Check the text-to-speech IDs and fixed workload."}
	}
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "Cannot write audio pricing output.", "No paid request was sent."}
	}
	return code, nil
}
