package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/video"
	"github.com/urfave/cli/v3"
)

func videoCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name:     "video",
		Usage:    "Video quotes and explicitly authorized generation",
		Commands: []*cli.Command{quoteCommand(handler), generateCommand(handler)},
		Action:   func(context.Context, *cli.Command) error { return fmt.Errorf("choose video quote or video generate") },
	}
}

func quoteCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name:      "quote",
		Usage:     "Request one free authorized API quote without submitting a job",
		ArgsUsage: "MODEL",
		Flags: []cli.Flag{
			&cli.IntFlag{Name: "seconds", Value: 5, OnlyOnce: true, Config: cli.IntegerConfig{Base: 10}, Usage: "Exact duration in seconds (1..60)"},
			&cli.StringFlag{Name: "resolution", Value: "720p"},
			&cli.StringFlag{Name: "input", Value: "text", Usage: "Input mode (text only)", Validator: func(value string) error { return enum(value, "text") }},
			budgetFlag(),
			&cli.StringFlag{Name: "api-key-file", Usage: "Private raw API key file; conflicts with ASKDODO_API_KEY"},
		},
		Action: func(ctx context.Context, command *cli.Command) error {
			inv, err := quoteInvocation(command)
			if err != nil {
				return err
			}
			return handler(ctx, inv)
		},
	}
}

func quoteInvocation(command *cli.Command) (Invocation, error) {
	if command.Args().Len() > 1 {
		return Invocation{}, fmt.Errorf("video %s requires exactly one model ID", command.Name)
	}
	model := command.Args().First()
	if model == "" {
		configured, err := config.DefaultModel("video")
		if err != nil || configured == "" {
			return Invocation{}, fmt.Errorf("provide a video model ID or configure video_model")
		}
		model = configured
	}
	for _, flag := range []string{"catalog-file", "catalog-source", "catalog-fetched-at"} {
		if command.IsSet(flag) {
			return Invocation{}, fmt.Errorf("--%s cannot be combined with an authorized quote", flag)
		}
	}
	request := video.Request{
		Model:      model,
		Resolution: command.String("resolution"),
		Input:      command.String("input"),
		Duration:   json.Number(strconv.Itoa(command.Int("seconds"))),
	}
	if err := video.ValidateRequest(request); err != nil {
		return Invocation{}, err
	}
	opts := defaults("price", "video")
	opts.IDs = []string{request.Model}
	opts.Seconds = []int{command.Int("seconds")}
	opts.Resolution = request.Resolution
	if command.IsSet("budget-usd") {
		budget, err := budgetValue(command.String("budget-usd"))
		if err != nil {
			return Invocation{}, err
		}
		opts.BudgetUSD = budget
	}
	if err := catalog.ValidateOptions(opts); err != nil {
		return Invocation{}, err
	}
	path := command.String("api-key-file")
	if command.IsSet("api-key-file") && strings.TrimSpace(path) == "" {
		return Invocation{}, fmt.Errorf("--api-key-file must be a nonempty path")
	}
	return Invocation{Options: opts, JSON: command.Bool("json"), Quote: &request, APIKeyFile: path}, nil
}
