package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/commands"
)

const maxPromptBytes = 1024 * 1024

var errQuoteExpired = errors.New("The quote expired while waiting for private input or payment confirmation; no job was submitted.")
var errPrivateInputCanceled = errors.New("Private input or payment confirmation was canceled; no job was submitted.")

func readPrivatePrompt(ctx context.Context, options commands.GenerateOptions, expires time.Time) (string, bool, error) {
	var reader io.Reader = os.Stdin
	var file *os.File
	if options.PromptFile != "" {
		info, err := os.Stat(options.PromptFile)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxPromptBytes {
			return "", false, fmt.Errorf("The selected private prompt must be a readable regular file of at most 1 MiB.")
		}
		file, err = os.Open(options.PromptFile)
		if err != nil {
			return "", false, fmt.Errorf("The selected private prompt file could not be read.")
		}
		defer file.Close()
		current, err := file.Stat()
		if err != nil || !os.SameFile(info, current) {
			return "", false, fmt.Errorf("The private prompt file changed while opening; no job was submitted.")
		}
		reader = file
	}
	type result struct {
		raw []byte
		err error
	}
	done := make(chan result, 1)
	go func() { raw, err := io.ReadAll(io.LimitReader(reader, maxPromptBytes+1)); done <- result{raw, err} }()
	timer := time.NewTimer(time.Until(expires))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return "", true, errPrivateInputCanceled
	case <-timer.C:
		return "", true, errQuoteExpired
	case input := <-done:
		if input.err != nil || len(input.raw) > maxPromptBytes {
			return "", true, fmt.Errorf("Private prompt input could not be read within the 1 MiB limit.")
		}
		return string(input.raw), true, nil
	}
}

// Payment confirmation comes only from the controlling terminal, never stdin.
// Piped prompt text and --json cannot substitute for typing the exact word PAY.
func confirmPayment(ctx context.Context, payload map[string]any, expires time.Time) (bool, error) {
	conditions, _ := payload["conditions"].(map[string]any)
	results, _ := payload["results"].([]map[string]any)
	if len(results) != 1 {
		return false, fmt.Errorf("The quote cannot be confirmed safely.")
	}
	summary := fmt.Sprintf("PAID VIDEO SUBMISSION\nModel: %s\nDuration: %v seconds\nResolution: %s\nOutputs: 1\nQuoted unit USD: %v\nQuoted total USD: %v\nBudget USD: %v", conditions["model"], conditions["duration_seconds"], conditions["resolution"], results[0]["unit_usd"], results[0]["total_usd"], conditions["budget_usd"])
	return confirmPaidSummary(ctx, summary, expires)
}

func confirmPaidSummary(ctx context.Context, summary string, expires time.Time) (bool, error) {
	return confirmPaidSummaryCount(ctx, summary, expires, 1)
}

func confirmPaidSummaryCount(ctx context.Context, summary string, expires time.Time, count int) (bool, error) {
	path := "/dev/tty"
	if runtime.GOOS == "windows" {
		path = "CONIN$"
	}
	terminal, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return false, fmt.Errorf("A real terminal is required for payment confirmation. Noninteractive paid execution requires --execute, --budget-usd, and --accept-price-change.")
	}
	defer terminal.Close()
	info, err := terminal.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false, fmt.Errorf("Payment confirmation requires a real controlling terminal.")
	}
	writer := io.Writer(terminal)
	if runtime.GOOS == "windows" {
		console, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
		if err != nil {
			return false, fmt.Errorf("A real output terminal is required for payment confirmation.")
		}
		defer console.Close()
		writer = console
	}
	authorization := "one paid request"
	if count > 1 {
		authorization = fmt.Sprintf("%d paid requests in this batch", count)
	}
	_, err = fmt.Fprintf(writer, "%s\nThe estimate is not locked. This check is not a server-enforced spending cap; the final charge may change.\nType PAY to authorize %s (estimate expires in %d seconds): ", summary, authorization, max(0, int(time.Until(expires).Seconds())))
	if err != nil {
		return false, fmt.Errorf("Payment confirmation could not be displayed; no job was submitted.")
	}
	type answer struct {
		line string
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		line, err := bufio.NewReader(io.LimitReader(terminal, 16)).ReadString('\n')
		done <- answer{line, err}
	}()
	timer := time.NewTimer(time.Until(expires))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false, errPrivateInputCanceled
	case <-timer.C:
		return false, errQuoteExpired
	case result := <-done:
		if result.err != nil {
			return false, nil
		}
		line := strings.TrimSuffix(strings.TrimSuffix(result.line, "\n"), "\r")
		return line == "PAY", nil
	}
}
