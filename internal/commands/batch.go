package commands

import (
	"context"
	"fmt"
	"strings"
	"time"

	batchpkg "github.com/askdodo-ai/askdodo-cli/internal/batch"
	"github.com/urfave/cli/v3"
)

// BatchOptions contains explicit batch consent and local state locations only.
type BatchOptions struct {
	Operation, File, StateDir, BudgetUSD string
	Execute, AcceptPriceChange, Refresh  bool
	Concurrency                          int
	Wait                                 time.Duration
}

func batchCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name: "batch", Usage: "Estimate a JSONL manifest or explicitly run it once with private recovery state",
		Commands: []*cli.Command{batchAction("estimate", handler), batchAction("run", handler), batchAction("status", handler), batchAction("resume", handler)},
		Action: func(context.Context, *cli.Command) error {
			return fmt.Errorf("choose batch estimate, run, status, or resume")
		},
	}
}
func batchAction(operation string, handler Handler) *cli.Command {
	flags := []cli.Flag{&cli.StringFlag{Name: "state-dir", Usage: "Owner-private batch state root; default user configuration askdodo/batch"}}
	if operation != "status" {
		flags = append(flags, budgetFlag())
	}
	if operation == "run" || operation == "resume" {
		flags = append(flags, &cli.BoolFlag{Name: "execute", Usage: "Authorize paid execution after complete preflight and one batch confirmation"}, &cli.BoolFlag{Name: "accept-price-change", Usage: "Accept noninteractive paid execution without a server hard spending cap; requires execute and budget"}, &cli.IntFlag{Name: "concurrency", Value: 1, Config: cli.IntegerConfig{Base: 10}, Usage: "Maximum simultaneous paid requests (1..4)"}, &cli.StringFlag{Name: "api-key-file", Usage: "Private key file; never read during default preview"})
	}
	if operation == "status" || operation == "resume" {
		flags = append(flags, &cli.BoolFlag{Name: "refresh", Usage: "Explicitly query existing server jobs; never resubmits unknown work"}, &cli.IntFlag{Name: "wait", Value: 0, Config: cli.IntegerConfig{Base: 10}, Usage: "Bounded refresh wait seconds (0..300); requires refresh"})
	}
	if operation == "status" {
		flags = append(flags, &cli.StringFlag{Name: "api-key-file", Usage: "Private API key file used only with explicit refresh"})
	}
	return &cli.Command{
		Name: operation, Usage: map[string]string{"estimate": "Read local inputs and public catalogs only", "run": "Preview by default; execute a new manifest once with explicit payment consent", "status": "Inspect private local state; refresh explicitly queries existing jobs", "resume": "Preview remaining work; execution dispatches only clearly unsubmitted items"}[operation], ArgsUsage: "MANIFEST.jsonl", Flags: flags,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if err := rejectOffline(cmd); err != nil {
				return err
			}
			if cmd.Args().Len() != 1 || strings.TrimSpace(cmd.Args().First()) == "" || cmd.Args().First() == "-" {
				return fmt.Errorf("provide one regular JSONL manifest file (stdin manifests are not supported)")
			}
			opts := BatchOptions{Operation: operation, File: cmd.Args().First(), StateDir: cmd.String("state-dir"), Execute: cmd.Bool("execute"), AcceptPriceChange: cmd.Bool("accept-price-change"), Refresh: cmd.Bool("refresh"), Concurrency: 1}
			for _, flag := range []string{"state-dir", "api-key-file"} {
				if cmd.IsSet(flag) && strings.TrimSpace(cmd.String(flag)) == "" {
					return fmt.Errorf("--%s must not be empty", flag)
				}
			}
			if cmd.IsSet("budget-usd") {
				amount, err := budgetValue(cmd.String("budget-usd"))
				if err != nil {
					return err
				}
				if _, err := batchpkg.Money(amount); err != nil {
					return err
				}
				opts.BudgetUSD = amount
			}
			if opts.Execute && opts.BudgetUSD == "" {
				return fmt.Errorf("batch execution requires an explicit total --budget-usd")
			}
			if opts.AcceptPriceChange && !opts.Execute {
				return fmt.Errorf("--accept-price-change requires --execute and --budget-usd")
			}
			if operation == "run" || operation == "resume" {
				opts.Concurrency = cmd.Int("concurrency")
				if opts.Concurrency < 1 || opts.Concurrency > 4 {
					return fmt.Errorf("--concurrency must be between 1 and 4")
				}
			}
			if operation == "status" || operation == "resume" {
				seconds := cmd.Int("wait")
				if seconds < 0 || seconds > 300 {
					return fmt.Errorf("--wait must be between 0 and 300 seconds")
				}
				if seconds > 0 && !opts.Refresh {
					return fmt.Errorf("--wait requires --refresh")
				}
				opts.Wait = time.Duration(seconds) * time.Second
			}
			return handler(ctx, Invocation{JSON: cmd.Bool("json"), APIKeyFile: cmd.String("api-key-file"), Batch: &opts})
		},
	}
}
