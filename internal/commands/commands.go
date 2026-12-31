// Package commands owns the command tree and argument validation.
package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/video"
	"github.com/urfave/cli/v3"
)

// ErrDisplayed stops after printing version information.
var ErrDisplayed = errors.New("information displayed")

// Invocation is a validated catalog operation and its explicit output/input options.
type Invocation struct {
	Options                                      catalog.Options
	JSON                                         bool
	CatalogFile, CatalogSource, CatalogFetchedAt string
	CatalogFileSet                               bool
	Quote                                        *video.Request
	APIKeyFile                                   string
	Generate                                     *GenerateOptions
	Job                                          *JobOptions
	Modality                                     *ModalityOptions
	ImageJob                                     *ImageJobOptions
	Usage                                        *UsageOptions
	MediaInput                                   *MediaInputOptions
	Batch                                        *BatchOptions
	Config                                       *ConfigOptions
	Doctor                                       *DoctorOptions
	Completion                                   *CompletionOptions
}

type Handler func(context.Context, Invocation) error

// New creates the actual urfave/cli command tree. Help is entirely offline.
func New(version string, stdout, stderr io.Writer, handler Handler) *cli.Command {
	root := &cli.Command{
		Name:                      "askdodo",
		Usage:                     "AskDodo model discovery, estimates, and explicitly authorized AI requests",
		Version:                   version,
		HideVersion:               true,
		HideHelpCommand:           true,
		DisableSliceFlagSeparator: true,
		Writer:                    stdout,
		ErrWriter:                 stderr,
		Flags:                     globalFlags(version, stdout),
		Commands: []*cli.Command{
			modelsCommand(handler),
			privacyCommand(handler),
			pricingCommand("price", "Estimate one model", handler),
			pricingCommand("compare", "Compare alternatives at the same workload", handler),
			videoCommand(handler),
			jobsCommand(handler),
			chatCommand(handler), imageCommand(handler), audioCommand(handler),
			usageCommand(handler),
			batchCommand(handler), configCommand(handler), doctorCommand(handler), completionCommand(handler),
		},
		Action: func(context.Context, *cli.Command) error {
			return fmt.Errorf("choose models, privacy, price, compare, video, jobs, chat, image, audio, usage, batch, config, doctor, or completion")
		},
	}
	configure(root)
	applyConfigurationDefaults(root)
	return root
}

func modelsCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name:   "models",
		Usage:  "Find text and video models",
		Flags:  modelFlags(),
		Action: action("models", "", handler),
		Commands: []*cli.Command{{
			Name:      "show",
			Usage:     "Inspect one exact model ID",
			ArgsUsage: "ID",
			Action:    action("show", "", handler),
		}},
	}
}

func privacyCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name:      "privacy",
		Usage:     "Inspect a text route's declared privacy",
		ArgsUsage: "ID",
		Flags:     privacyFlags(),
		Action:    action("privacy", "text", handler),
	}
}

func pricingCommand(operation, usage string, handler Handler) *cli.Command {
	return &cli.Command{
		Name:  operation,
		Usage: usage,
		Commands: []*cli.Command{
			{
				Name:      "video",
				ArgsUsage: "ID [ID...]",
				Flags:     videoFlags(),
				Action:    action(operation, "video", handler),
			},
			{Name: "image", ArgsUsage: "ID [ID...]", Flags: imagePriceFlags(), Action: action(operation, "image", handler)},
			{Name: "audio", ArgsUsage: "ID [ID...]", Flags: audioPriceFlags(), Action: action(operation, "audio", handler)},
			{
				Name:      "text",
				ArgsUsage: "ID [ID...]",
				Flags:     textFlags(),
				Action:    action(operation, "text", handler),
			},
		},
		Action: func(context.Context, *cli.Command) error {
			return fmt.Errorf("choose text, video, image, or audio")
		},
	}
}

func action(operation, kind string, handler Handler) cli.ActionFunc {
	return func(ctx context.Context, cmd *cli.Command) error {
		invocation, err := invocation(cmd, operation, kind)
		if err != nil {
			return err
		}
		return handler(ctx, invocation)
	}
}

func defaults(operation, kind string) catalog.Options {
	return catalog.Options{
		Command:      operation,
		Type:         kind,
		Resolution:   "720p",
		AspectRatio:  "16:9",
		Audio:        true,
		Seconds:      []int{5},
		Clips:        json.Number("1"),
		Requests:     json.Number("1"),
		InputTokens:  json.Number("0"),
		OutputTokens: json.Number("0"),
	}
}

func configure(command *cli.Command) {
	command.DisableSliceFlagSeparator = true
	command.OnUsageError = func(_ context.Context, _ *cli.Command, err error, _ bool) error { return err }
	command.ExitErrHandler = func(context.Context, *cli.Command, error) {}
	for _, child := range command.Commands {
		configure(child)
	}
}
