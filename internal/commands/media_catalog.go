package commands

import (
	"fmt"
	"strings"

	"github.com/urfave/cli/v3"
)

// MediaInputOptions contains only local input locations, never text or a secret.
type MediaInputOptions struct {
	File  string
	Stdin bool
}

func imagePriceFlags() []cli.Flag {
	return []cli.Flag{budgetFlag(), &cli.StringFlag{Name: "resolution", Value: "1K", Usage: "Exact public image size tier"}, countFlag("requests", "1", true, false)}
}
func audioPriceFlags() []cli.Flag {
	return []cli.Flag{
		budgetFlag(), countFlag("requests", "1", true, false),
		&cli.StringFlag{Name: "voice", Usage: "One declared voice (otherwise each model's declared default)"},
		&cli.StringFlag{Name: "format", Usage: "One declared response format (otherwise each model's declared default)"},
		&cli.StringFlag{Name: "text-file", Aliases: []string{"prompt-file"}, Usage: "Count the same private UTF-8 text locally for every model; never upload"},
		&cli.BoolFlag{Name: "text-stdin", Aliases: []string{"prompt-stdin"}, Usage: "Read the private text once from stdin for anonymous TTS pricing"},
	}
}
func mediaInput(cmd *cli.Command) (*MediaInputOptions, error) {
	file, stdin := cmd.String("text-file"), cmd.Bool("text-stdin")
	if cmd.IsSet("text-file") && strings.TrimSpace(file) == "" {
		return nil, fmt.Errorf("--text-file must be a nonempty file path")
	}
	if (file != "") == stdin {
		return nil, fmt.Errorf("audio pricing requires exactly one --text-file or --text-stdin")
	}
	return &MediaInputOptions{File: file, Stdin: stdin}, nil
}
