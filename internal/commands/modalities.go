package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/urfave/cli/v3"
)

// ModalityOptions contains private-input locations and explicit payment consent,
// never the input text or an API key value.
type ModalityOptions struct {
	Kind, Model, PromptFile, Output, JobsDir, Resolution, Voice, Format, BudgetUSD string
	PromptStdin, Execute, AcceptPriceChange, RequireZDR, RequireTEE                bool
	MaxTokens                                                                      int
	InputTokens                                                                    json.Number
}

type ImageJobOptions struct {
	Operation, ID, Output, JobsDir string
	Wait                           time.Duration
}

func chatCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name: "chat", Usage: "Estimate one non-streaming text request; execution is explicit and paid", ArgsUsage: "MODEL",
		Flags: modalityFlags("chat"), Action: modalityAction("chat", handler),
	}
}

func imageCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name: "image", Usage: "Estimate or explicitly generate one reference-free image, then resume its existing job",
		Commands: []*cli.Command{
			{Name: "generate", Usage: "Estimate one image by default; paid execution requires budget and consent", ArgsUsage: "MODEL", Flags: modalityFlags("image"), Action: modalityAction("image", handler)},
			imageJobCommand("status", handler), imageJobCommand("download", handler),
		},
		Action: func(context.Context, *cli.Command) error {
			return fmt.Errorf("choose image generate, image status, or image download")
		},
	}
}

func audioCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name: "audio", Usage: "Speech estimation and explicitly authorized synthesis",
		Commands: []*cli.Command{{Name: "speech", Usage: "Estimate one local text segment; paid synthesis requires budget and a new output path", ArgsUsage: "MODEL", Flags: modalityFlags("speech"), Action: modalityAction("speech", handler)}},
		Action:   func(context.Context, *cli.Command) error { return fmt.Errorf("choose audio speech") },
	}
}

func modalityFlags(kind string) []cli.Flag {
	inputFile := &cli.StringFlag{Name: "prompt-file", Usage: "Private input file; preview reads locally only, never uploads"}
	inputStdin := &cli.BoolFlag{Name: "prompt-stdin", Usage: "Read private input locally from stdin; never used for payment confirmation"}
	if kind == "speech" {
		inputFile.Aliases = []string{"text-file"}
		inputStdin.Aliases = []string{"text-stdin"}
	}
	flags := []cli.Flag{
		inputFile, inputStdin, budgetFlag(),
		&cli.BoolFlag{Name: "execute", Usage: "Authorize one paid request after estimate and budget checks"},
		&cli.BoolFlag{Name: "accept-price-change", Usage: "Allow noninteractive paid execution without a hard spending cap; requires --execute and --budget-usd"},
		&cli.StringFlag{Name: "api-key-file", Usage: "Private API key file; conflicts with ASKDODO_API_KEY; not read during preview"},
	}
	switch kind {
	case "chat":
		flags = append(flags, &cli.IntFlag{Name: "max-tokens", Value: 256, Config: cli.IntegerConfig{Base: 10}, Usage: "Maximum output-token allowance; not a total spending cap"}, &cli.StringFlag{Name: "input-tokens", Usage: "Optional local user-input estimate; with text, use the larger of it and the local byte heuristic. Added gateway/model input can raise usage"})
		flags = append(flags, privacyFlags()...)
	case "image":
		flags = append(flags, &cli.StringFlag{Name: "resolution", Value: "1K", Usage: "Exact published resolution"}, &cli.StringFlag{Name: "jobs-dir", Usage: "Private image-job recovery directory"})
	case "speech":
		flags = append(flags, &cli.StringFlag{Name: "voice", Usage: "Published voice; default comes from the unique matching catalog row"}, &cli.StringFlag{Name: "format", Usage: "Published self-describing audio format; default comes from the catalog"}, &cli.StringFlag{Name: "output", Usage: "Explicit new output file, required for execution; never overwritten"})
	}
	return flags
}

func modalityAction(kind string, handler Handler) cli.ActionFunc {
	return func(ctx context.Context, cmd *cli.Command) error {
		if cmd.Args().Len() > 1 {
			return fmt.Errorf("provide exactly one model ID")
		}
		model := cmd.Args().First()
		if model == "" {
			configured, err := config.DefaultModel(map[string]string{"chat": "text", "image": "image", "speech": "audio"}[kind])
			if err != nil || configured == "" {
				return fmt.Errorf("provide a model ID or configure the corresponding safe model default")
			}
			model = configured
		}
		if err := rejectOffline(cmd); err != nil {
			return err
		}
		opts := ModalityOptions{
			Kind: kind, Model: model, PromptFile: cmd.String("prompt-file"), PromptStdin: cmd.Bool("prompt-stdin"),
			Execute: cmd.Bool("execute"), AcceptPriceChange: cmd.Bool("accept-price-change"),
			Resolution: cmd.String("resolution"), Voice: cmd.String("voice"), Format: cmd.String("format"), Output: cmd.String("output"), JobsDir: cmd.String("jobs-dir"),
			MaxTokens: cmd.Int("max-tokens"), RequireZDR: cmd.Bool("require-zdr"), RequireTEE: cmd.Bool("require-tee"),
		}
		for _, flag := range []string{"prompt-file", "api-key-file", "jobs-dir", "voice", "format", "output", "resolution", "input-tokens"} {
			if cmd.IsSet(flag) && strings.TrimSpace(cmd.String(flag)) == "" {
				return fmt.Errorf("--%s must not be empty", flag)
			}
		}
		if opts.PromptFile != "" && opts.PromptStdin {
			return fmt.Errorf("choose --prompt-file or --prompt-stdin, not both")
		}
		if cmd.IsSet("budget-usd") {
			budget, err := budgetValue(cmd.String("budget-usd"))
			if err != nil {
				return err
			}
			opts.BudgetUSD = budget
			// Retain the same bounded nonnegative monetary validation as existing commands.
			validated := defaults("price", "video")
			validated.IDs = []string{opts.Model}
			validated.BudgetUSD = budget
			if err := catalog.ValidateOptions(validated); err != nil {
				return err
			}
		}
		if opts.AcceptPriceChange && !opts.Execute {
			return fmt.Errorf("--accept-price-change requires --execute and --budget-usd")
		}
		if opts.Execute && opts.BudgetUSD == "" {
			return fmt.Errorf("--execute requires an explicit --budget-usd")
		}
		if kind == "chat" {
			if opts.MaxTokens <= 0 || opts.MaxTokens > 1000000 {
				return fmt.Errorf("--max-tokens must be between 1 and 1000000")
			}
			if cmd.IsSet("input-tokens") {
				number, err := count(cmd.String("input-tokens"), true)
				if err != nil {
					return err
				}
				opts.InputTokens = number
			}
			if opts.PromptFile == "" && !opts.PromptStdin && (opts.InputTokens == "" || opts.Execute) {
				return fmt.Errorf("provide private text input, or --input-tokens for a preview only")
			}
		}
		if kind == "speech" && opts.PromptFile == "" && !opts.PromptStdin {
			return fmt.Errorf("speech estimation requires --prompt-file or --prompt-stdin (text aliases are supported)")
		}
		if kind == "image" && opts.Execute && opts.PromptFile == "" && !opts.PromptStdin {
			return fmt.Errorf("image execution requires --prompt-file or --prompt-stdin")
		}
		if kind == "speech" && opts.Execute && opts.Output == "" {
			return fmt.Errorf("speech execution requires an explicit new --output path")
		}
		return handler(ctx, Invocation{JSON: cmd.Bool("json"), APIKeyFile: cmd.String("api-key-file"), Modality: &opts})
	}
}

func rejectOffline(cmd *cli.Command) error {
	for _, flag := range []string{"catalog-file", "catalog-source", "catalog-fetched-at"} {
		if cmd.IsSet(flag) {
			return fmt.Errorf("--%s cannot override this live operation", flag)
		}
	}
	return nil
}

func imageJobCommand(operation string, handler Handler) *cli.Command {
	flags := []cli.Flag{&cli.StringFlag{Name: "jobs-dir", Usage: "Private image-job recovery directory"}, &cli.IntFlag{Name: "wait", Value: 0, Config: cli.IntegerConfig{Base: 10}, Usage: "Bounded wait in seconds (0: one query; maximum 300)"}, &cli.StringFlag{Name: "api-key-file", Usage: "Private API key file"}}
	if operation == "download" {
		flags = append(flags, &cli.StringFlag{Name: "output", Required: true, Usage: "Explicit new destination file; never overwritten"})
	}
	return &cli.Command{
		Name: operation, Usage: "Resume an existing image job without generating again", ArgsUsage: "LOCAL_OR_SERVER_JOB_ID", Flags: flags,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if err := rejectOffline(cmd); err != nil {
				return err
			}
			if cmd.Args().Len() != 1 || cmd.Args().First() == "" {
				return fmt.Errorf("provide exactly one local or server image job ID")
			}
			seconds := cmd.Int("wait")
			if seconds < 0 || seconds > 300 {
				return fmt.Errorf("--wait must be between 0 and 300 seconds")
			}
			for _, flag := range []string{"jobs-dir", "api-key-file", "output"} {
				if cmd.IsSet(flag) && strings.TrimSpace(cmd.String(flag)) == "" {
					return fmt.Errorf("--%s must not be empty", flag)
				}
			}
			return handler(ctx, Invocation{JSON: cmd.Bool("json"), APIKeyFile: cmd.String("api-key-file"), ImageJob: &ImageJobOptions{Operation: operation, ID: cmd.Args().First(), JobsDir: cmd.String("jobs-dir"), Output: cmd.String("output"), Wait: time.Duration(seconds) * time.Second}})
		},
	}
}
