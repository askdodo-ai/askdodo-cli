package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/urfave/cli/v3"
)

type preferenceSource struct {
	root  *cli.Command
	value string
	found bool
	key   string
}

func (source preferenceSource) String() string   { return "validated non-sensitive preferences" }
func (source preferenceSource) GoString() string { return source.String() }
func (source preferenceSource) Lookup() (string, bool) {
	if source.key == "json" && source.root.Args().First() == "completion" {
		return "", false
	}
	return source.value, source.found
}

// Safe sources apply only when urfave has not seen an explicit command-line flag.
// Invalid preferences stop ordinary actions, but maintenance/help/version remain usable.
func applyConfigurationDefaults(root *cli.Command) {
	defaults, loadErr := config.LoadDefaults()
	var apply func(*cli.Command, []string)
	apply = func(command *cli.Command, path []string) {
		for _, flag := range command.Flags {
			key := settingForFlag(path, flag.Names()[0])
			if key == "" {
				continue
			}
			value, _, found := defaults.Get(key)
			source := cli.NewValueSourceChain(preferenceSource{root: root, value: value, found: found, key: key})
			switch typed := flag.(type) {
			case *cli.StringFlag:
				typed.Sources = source
			case *cli.BoolFlag:
				typed.Sources = source
			case *cli.IntFlag:
				typed.Sources = source
			}
		}
		for _, child := range command.Commands {
			apply(child, append(append([]string{}, path...), child.Name))
		}
	}
	apply(root, nil)
	previous := root.Before
	root.Before = func(ctx context.Context, command *cli.Command) (context.Context, error) {
		name := root.Args().First()
		if loadErr != nil && !root.Bool("version") && name != "config" && name != "doctor" && name != "completion" && name != "" {
			return ctx, fmt.Errorf("Safe preferences could not be loaded. Run doctor or config list to inspect them; no operation was executed.")
		}
		if previous != nil {
			return previous(ctx, command)
		}
		return ctx, nil
	}
}
func settingForFlag(path []string, name string) string {
	switch name {
	case "json":
		return "json"
	case "max-tokens":
		return "max_tokens"
	case "voice":
		return "voice"
	case "format":
		return "format"
	case "resolution":
		for _, part := range path {
			if part == "image" {
				return "image_resolution"
			}
			if part == "video" {
				return "video_resolution"
			}
		}
	case "require-zdr", "require-tee":
		// Price/compare video must not inherit text-only privacy constraints.
		for _, part := range path {
			if part == "video" || part == "image" || part == "audio" {
				return ""
			}
		}
		return strings.ReplaceAll(name, "-", "_")
	}
	return ""
}
