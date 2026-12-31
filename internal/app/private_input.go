package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

func readLocalInput(ctx context.Context, path string, stdin bool) (string, error) {
	var reader io.Reader = os.Stdin
	var file *os.File
	if path != "" {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxPromptBytes {
			return "", fmt.Errorf("Private input must be a readable regular file of at most 1 MiB.")
		}
		file, err = os.Open(path)
		if err != nil {
			return "", fmt.Errorf("The selected private input file could not be read.")
		}
		defer file.Close()
		opened, err := file.Stat()
		if err != nil || !os.SameFile(info, opened) {
			return "", fmt.Errorf("Private input changed while opening.")
		}
		reader = file
	} else if !stdin {
		return "", fmt.Errorf("A private input source is required.")
	}
	type result struct {
		raw []byte
		err error
	}
	done := make(chan result, 1)
	go func() { raw, err := io.ReadAll(io.LimitReader(reader, maxPromptBytes+1)); done <- result{raw, err} }()
	select {
	case <-ctx.Done():
		return "", fmt.Errorf("Private input was canceled before any upload.")
	case value := <-done:
		if value.err != nil || len(value.raw) > maxPromptBytes || !utf8.Valid(value.raw) || strings.TrimSpace(string(value.raw)) == "" {
			return "", fmt.Errorf("Private input must be nonempty valid UTF-8 within the 1 MiB limit.")
		}
		return string(value.raw), nil
	}
}
