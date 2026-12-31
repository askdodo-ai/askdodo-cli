package commands

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/video"
	"github.com/urfave/cli/v3"
)

// JobOptions uses either a private local ID or an explicit server identity.
type JobOptions struct {
	Operation, LocalID, Model, QueueID, Output, JobsDir string
	Wait                                                time.Duration
}

func jobsCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name:     "jobs",
		Usage:    "Resume an existing video job without submitting it again",
		Commands: []*cli.Command{jobsListCommand(handler), jobCommand("status", handler), jobCommand("download", handler)},
		Action: func(context.Context, *cli.Command) error {
			return fmt.Errorf("choose jobs list, jobs status, or jobs download")
		},
	}
}

func jobsListCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name:  "list",
		Usage: "List private local recovery records offline; no credentials or network",
		Flags: []cli.Flag{&cli.StringFlag{Name: "jobs-dir", Usage: "Private local recovery-record directory"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 0 {
				return fmt.Errorf("jobs list takes no positional arguments")
			}
			for _, flag := range []string{"catalog-file", "catalog-source", "catalog-fetched-at"} {
				if cmd.IsSet(flag) {
					return fmt.Errorf("--%s cannot be combined with jobs list", flag)
				}
			}
			if cmd.IsSet("jobs-dir") && strings.TrimSpace(cmd.String("jobs-dir")) == "" {
				return fmt.Errorf("--jobs-dir must not be empty")
			}
			return handler(ctx, Invocation{JSON: cmd.Bool("json"), Job: &JobOptions{Operation: "list", JobsDir: cmd.String("jobs-dir")}})
		},
	}
}

func jobCommand(operation string, handler Handler) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "model", Usage: "Server model, paired with a real queue UUID"},
		&cli.StringFlag{Name: "queue-id", Usage: "Real server queue UUID; requires --model"},
		&cli.StringFlag{Name: "jobs-dir", Usage: "Private local recovery-record directory"},
		&cli.IntFlag{Name: "wait", Value: 0, Config: cli.IntegerConfig{Base: 10}, Usage: "Poll for at most this many seconds (0: one query; maximum 300)"},
		&cli.StringFlag{Name: "api-key-file", Usage: "Private raw API key file; conflicts with ASKDODO_API_KEY"},
	}
	if operation == "download" {
		flags = append(flags, &cli.StringFlag{Name: "output", Required: true, Usage: "Explicit local destination; never overwrites an existing file"})
	}
	return &cli.Command{
		Name:      operation,
		Usage:     map[string]string{"status": "Query one existing job", "download": "Download one completed job to an explicit new file"}[operation],
		ArgsUsage: "[LOCAL_JOB_ID or SERVER_QUEUE_UUID --model MODEL]",
		Flags:     flags,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			inv, err := jobInvocation(cmd, operation)
			if err != nil {
				return err
			}
			return handler(ctx, inv)
		},
	}
}

func jobInvocation(cmd *cli.Command, operation string) (Invocation, error) {
	for _, flag := range []string{"catalog-file", "catalog-source", "catalog-fetched-at"} {
		if cmd.IsSet(flag) {
			return Invocation{}, fmt.Errorf("--%s cannot be combined with jobs", flag)
		}
	}
	if cmd.Args().Len() > 1 {
		return Invocation{}, fmt.Errorf("provide one local job ID or one server queue UUID")
	}
	opts := JobOptions{
		Operation: operation,
		Model:     cmd.String("model"),
		QueueID:   cmd.String("queue-id"),
		JobsDir:   cmd.String("jobs-dir"),
		Output:    cmd.String("output"),
	}
	for _, flag := range []string{"model", "queue-id", "jobs-dir", "output", "api-key-file"} {
		if cmd.IsSet(flag) && strings.TrimSpace(cmd.String(flag)) == "" {
			return Invocation{}, fmt.Errorf("--%s must not be empty", flag)
		}
	}
	if opts.Model != "" {
		if opts.QueueID != "" && cmd.Args().Len() > 0 {
			return Invocation{}, fmt.Errorf("provide the server queue UUID once")
		}
		if opts.QueueID == "" {
			opts.QueueID = cmd.Args().First()
		}
		if err := video.ValidateIdentity(video.Identity{Model: opts.Model, QueueID: opts.QueueID}); err != nil {
			return Invocation{}, err
		}
	} else {
		if opts.QueueID != "" {
			return Invocation{}, fmt.Errorf("--queue-id requires --model")
		}
		opts.LocalID = cmd.Args().First()
		if opts.LocalID == "" {
			return Invocation{}, fmt.Errorf("provide a local job ID or --model with a real server queue UUID")
		}
	}
	seconds := cmd.Int("wait")
	if seconds < 0 || seconds > 300 {
		return Invocation{}, fmt.Errorf("--wait must be between 0 and 300 seconds")
	}
	opts.Wait = time.Duration(seconds) * time.Second
	return Invocation{JSON: cmd.Bool("json"), APIKeyFile: cmd.String("api-key-file"), Job: &opts}, nil
}
