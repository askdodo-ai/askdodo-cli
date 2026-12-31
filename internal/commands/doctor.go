package commands

import (
	"context"
	"fmt"
	"github.com/urfave/cli/v3"
)

type DoctorOptions struct{}

func doctorCommand(handler Handler) *cli.Command {
	return &cli.Command{Name: "doctor", Usage: "Inspect local CLI setup offline without reading credentials", Action: func(ctx context.Context, cmd *cli.Command) error {
		if cmd.Args().Len() != 0 {
			return fmt.Errorf("doctor takes no positional arguments")
		}
		return handler(ctx, Invocation{JSON: cmd.Bool("json"), Doctor: &DoctorOptions{}})
	}}
}
