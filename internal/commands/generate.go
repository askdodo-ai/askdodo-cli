package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/urfave/cli/v3"
)

// GenerateOptions keeps payment authorization separate from quote parameters.
type GenerateOptions struct {
	Execute, AcceptPriceChange, PromptStdin bool
	PromptFile, JobsDir                     string
}

func generateCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name:        "generate",
		Usage:       "Preview a free quote; paid submission requires explicit execution and budget",
		ArgsUsage:   "MODEL",
		Description: "Default: quote only; does not read a prompt or submit a job. --execute requires a budget and one prompt source. Interactive execution requires typing PAY on a real terminal. Noninteractive execution additionally requires --accept-price-change: the quote check is not a server-enforced spending cap.",
		Flags: []cli.Flag{
			&cli.IntFlag{Name: "seconds", Value: 5, OnlyOnce: true, Config: cli.IntegerConfig{Base: 10}, Usage: "One output duration (1..60 seconds)"},
			&cli.StringFlag{Name: "resolution", Value: "720p"},
			&cli.StringFlag{Name: "input", Value: "text", Usage: "Text input only", Validator: func(value string) error { return enum(value, "text") }},
			budgetFlag(),
			&cli.StringFlag{Name: "api-key-file", Usage: "Private raw API key file; conflicts with ASKDODO_API_KEY"},
			&cli.BoolFlag{Name: "execute", Usage: "Authorize one paid submission after the quote and budget checks"},
			&cli.BoolFlag{Name: "accept-price-change", Usage: "Explicitly accept paid noninteractive execution without a hard spending cap; requires --execute and --budget-usd"},
			&cli.StringFlag{Name: "prompt-file", Usage: "Read the private prompt from this regular file only with --execute"},
			&cli.BoolFlag{Name: "prompt-stdin", Usage: "Read the private prompt from stdin only with --execute; never used for payment confirmation"},
			&cli.StringFlag{Name: "jobs-dir", Usage: "Private local recovery-record directory"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			inv, err := quoteInvocation(cmd)
			if err != nil {
				return err
			}
			opts := GenerateOptions{
				Execute:           cmd.Bool("execute"),
				AcceptPriceChange: cmd.Bool("accept-price-change"),
				PromptStdin:       cmd.Bool("prompt-stdin"),
				PromptFile:        cmd.String("prompt-file"),
				JobsDir:           cmd.String("jobs-dir"),
			}
			if cmd.IsSet("prompt-file") && strings.TrimSpace(opts.PromptFile) == "" {
				return fmt.Errorf("--prompt-file must be a nonempty path")
			}
			if cmd.IsSet("jobs-dir") && strings.TrimSpace(opts.JobsDir) == "" {
				return fmt.Errorf("--jobs-dir must be a nonempty path")
			}
			if opts.PromptFile != "" && opts.PromptStdin {
				return fmt.Errorf("choose --prompt-file or --prompt-stdin, not both")
			}
			if opts.AcceptPriceChange && !opts.Execute {
				return fmt.Errorf("--accept-price-change requires --execute and --budget-usd")
			}
			if opts.Execute {
				if inv.Options.BudgetUSD == "" {
					return fmt.Errorf("--execute requires an explicit --budget-usd")
				}
				if opts.PromptFile == "" && !opts.PromptStdin {
					return fmt.Errorf("--execute requires --prompt-file or --prompt-stdin")
				}
			}
			inv.Generate = &opts
			return handler(ctx, inv)
		},
	}
}
