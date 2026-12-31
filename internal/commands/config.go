package commands

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"
)

type ConfigOptions struct{ Operation, Key, Value string }

func configCommand(handler Handler) *cli.Command {
	children := []*cli.Command{}
	for _, operation := range []string{"init", "set", "list"} {
		current := operation
		usage := map[string]string{"init": "Create a safe preferences file without overwriting one", "set": "Set one non-sensitive default; empty value removes its file setting", "list": "List effective safe defaults and their sources"}[operation]
		children = append(children, &cli.Command{Name: operation, Usage: usage, Action: func(ctx context.Context, cmd *cli.Command) error {
			opts := ConfigOptions{Operation: current}
			if current == "set" {
				if cmd.Args().Len() != 2 {
					return fmt.Errorf("config set requires KEY VALUE")
				}
				opts.Key = cmd.Args().Get(0)
				opts.Value = cmd.Args().Get(1)
			} else if cmd.Args().Len() != 0 {
				return fmt.Errorf("config init/list take no positional arguments")
			}
			return handler(ctx, Invocation{JSON: cmd.Bool("json"), Config: &opts})
		}})
	}
	return &cli.Command{Name: "config", Usage: "Manage non-sensitive defaults only; never credentials, payment consent or paths", Commands: children, Action: func(context.Context, *cli.Command) error {
		return fmt.Errorf("choose config init, config set, or config list")
	}}
}
