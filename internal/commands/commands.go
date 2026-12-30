// Package commands owns the command tree and argument validation.
package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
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
}

type Handler func(context.Context, Invocation) error

func privacyFlags() []cli.Flag {
	return []cli.Flag{&cli.BoolFlag{Name: "require-zdr", Usage: "Require declared zero data retention"}, &cli.BoolFlag{Name: "require-tee", Usage: "Require a declared trusted execution environment"}}
}

func enum(value string, choices ...string) error {
	for _, choice := range choices {
		if value == choice {
			return nil
		}
	}
	return fmt.Errorf("invalid value %q (choose %s)", value, strings.Join(choices, ", "))
}

func count(value string, positive bool) (json.Number, error) {
	compact := strings.ReplaceAll(value, "_", "")
	if len(compact) == 0 || len(compact) > 1000 {
		return "", fmt.Errorf("workload must be a decimal integer")
	}
	// Python int accepts signs and leading zeros; normalize those for strict JSON numbers.
	number, ok := new(big.Int).SetString(compact, 10)
	if !ok {
		return "", fmt.Errorf("workload must be a decimal integer")
	}
	if number.Sign() < 0 || (positive && number.Sign() == 0) {
		return "", fmt.Errorf("workload must be %s", map[bool]string{true: "positive", false: "nonnegative"}[positive])
	}
	ceiling := new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)
	if number.Cmp(ceiling) >= 0 {
		return "", fmt.Errorf("workload exceeds supported size (<10^30)")
	}
	return json.Number(number.String()), nil
}

func countFlag(name, fallback string, positive, required bool) cli.Flag {
	return &cli.StringFlag{Name: name, Value: fallback, Required: required, Usage: "Workload count (decimal integer)", Validator: func(value string) error { _, err := count(value, positive); return err }}
}

// New creates the actual urfave/cli command tree. Help is entirely offline.
func New(version string, stdout, stderr io.Writer, handler Handler) *cli.Command {
	action := func(operation, kind string) cli.ActionFunc {
		return func(ctx context.Context, cmd *cli.Command) error {
			opts := catalog.Options{Command: operation, Type: kind, Search: cmd.String("search"), Resolution: "720p", AspectRatio: "16:9", Audio: true, Seconds: []int{5}, Clips: json.Number("1"), Requests: json.Number("1"), InputTokens: json.Number("0"), OutputTokens: json.Number("0")}
			if kind == "" {
				opts.Type = cmd.String("type")
			}
			opts.IDs = cmd.Args().Slice()
			opts.RequireZDR = cmd.Bool("require-zdr")
			opts.RequireTEE = cmd.Bool("require-tee")
			if operation == "models" && len(opts.IDs) > 0 {
				return fmt.Errorf("use models show ID to inspect one model")
			}
			if operation == "show" && opts.Search != "" {
				return fmt.Errorf("--search cannot be combined with models show")
			}
			if (operation == "show" || operation == "privacy" || operation == "price") && len(opts.IDs) != 1 {
				return fmt.Errorf("%s requires exactly one model ID", operation)
			}
			if operation == "compare" && len(opts.IDs) < 2 {
				return fmt.Errorf("compare requires at least two model IDs")
			}
			seen := map[string]bool{}
			for _, id := range opts.IDs {
				if id == "" || seen[id] {
					return fmt.Errorf("model IDs must be nonempty and must not be repeated")
				}
				seen[id] = true
			}
			if (opts.RequireZDR || opts.RequireTEE) && opts.Type != "text" {
				return fmt.Errorf("privacy filters require --type text")
			}
			if operation == "price" || operation == "compare" {
				opts.BudgetUSD = cmd.String("budget-usd")
				if cmd.IsSet("budget-usd") && opts.BudgetUSD == "" {
					return fmt.Errorf("--budget-usd requires a decimal USD amount")
				}
				if kind == "video" {
					opts.Resolution = cmd.String("resolution")
					opts.AspectRatio = cmd.String("aspect-ratio")
					opts.Audio = cmd.String("audio") == "on"
					opts.Seconds = cmd.IntSlice("seconds")
					var err error
					opts.Clips, err = count(cmd.String("clips"), true)
					if err != nil {
						return err
					}
					for _, seconds := range opts.Seconds {
						if seconds <= 0 {
							return fmt.Errorf("seconds must be positive integers")
						}
					}
				} else {
					var err error
					opts.InputTokens, err = count(cmd.String("input-tokens"), false)
					if err != nil {
						return err
					}
					opts.OutputTokens, err = count(cmd.String("output-tokens"), false)
					if err != nil {
						return err
					}
					opts.Requests, err = count(cmd.String("requests"), true)
					if err != nil {
						return err
					}
					if opts.InputTokens == "0" && opts.OutputTokens == "0" {
						return fmt.Errorf("at least one token count must be positive")
					}
				}
			}
			inv := Invocation{Options: opts, JSON: cmd.Bool("json"), CatalogFile: cmd.String("catalog-file"), CatalogSource: cmd.String("catalog-source"), CatalogFetchedAt: cmd.String("catalog-fetched-at"), CatalogFileSet: cmd.IsSet("catalog-file")}
			if inv.CatalogFileSet && strings.TrimSpace(inv.CatalogFile) == "" {
				return fmt.Errorf("--catalog-file must be a nonempty file path")
			}
			if !inv.CatalogFileSet && (inv.CatalogSource != "" || inv.CatalogFetchedAt != "") {
				return fmt.Errorf("--catalog-source and --catalog-fetched-at require --catalog-file")
			}
			return handler(ctx, inv)
		}
	}
	models := &cli.Command{Name: "models", Usage: "Find text and video models", Flags: append([]cli.Flag{&cli.StringFlag{Name: "type", Value: "all", Usage: "text or video (default: both)", Validator: func(v string) error { return enum(v, "all", "text", "video") }}, &cli.StringFlag{Name: "search", Usage: "Search model IDs or names"}}, privacyFlags()...), Action: action("models", "")}
	models.Commands = []*cli.Command{{Name: "show", Usage: "Inspect one exact model ID", ArgsUsage: "ID", Action: action("show", "")}}
	privacy := &cli.Command{Name: "privacy", Usage: "Inspect a text route's declared privacy", ArgsUsage: "ID", Flags: privacyFlags(), Action: action("privacy", "text")}
	children := []*cli.Command{models, privacy}
	for _, operation := range []string{"price", "compare"} {
		group := &cli.Command{Name: operation, Usage: map[string]string{"price": "Estimate one model", "compare": "Compare alternatives at the same workload"}[operation], Action: func(context.Context, *cli.Command) error { return fmt.Errorf("choose text or video") }}
		for _, kind := range []string{"video", "text"} {
			flags := []cli.Flag{&cli.StringFlag{Name: "budget-usd", Usage: "Compare the total to this USD budget"}}
			if kind == "video" {
				flags = append(flags, &cli.IntSliceFlag{Name: "seconds", Value: []int{5}, Config: cli.IntegerConfig{Base: 10}, Usage: "Exact duration; repeat for independent scenarios"}, &cli.StringFlag{Name: "resolution", Value: "720p"}, &cli.StringFlag{Name: "aspect-ratio", Value: "16:9"}, &cli.StringFlag{Name: "audio", Value: "on", Validator: func(v string) error { return enum(v, "on", "off") }}, countFlag("clips", "1", true, false))
			} else {
				flags = append(flags, countFlag("input-tokens", "", false, true), countFlag("output-tokens", "", false, true), countFlag("requests", "1", true, false))
				flags = append(flags, privacyFlags()...)
			}
			group.Commands = append(group.Commands, &cli.Command{Name: kind, ArgsUsage: "ID [ID...]", Flags: flags, Action: action(operation, kind)})
		}
		children = append(children, group)
	}
	root := &cli.Command{Name: "askdodo", Usage: "Read-only AskDodo public model discovery and estimates", Version: version, HideVersion: true, HideHelpCommand: true, DisableSliceFlagSeparator: true, Writer: stdout, ErrWriter: stderr, Commands: children, Flags: []cli.Flag{&cli.BoolFlag{Name: "json", Usage: "Output one strict JSON document"}, &cli.StringFlag{Name: "catalog-file", Usage: "Explicit offline snapshot path"}, &cli.StringFlag{Name: "catalog-source", Usage: "Supply missing original snapshot source"}, &cli.StringFlag{Name: "catalog-fetched-at", Usage: "Supply missing original snapshot ISO 8601 timestamp"}, &cli.BoolFlag{Name: "version", Usage: "Print version", Action: func(context.Context, *cli.Command, bool) error {
		fmt.Fprintln(stdout, "askdodo "+version)
		return ErrDisplayed
	}}}, Action: func(context.Context, *cli.Command) error {
		return fmt.Errorf("choose models, privacy, price, or compare")
	}}
	configure(root)
	return root
}

func configure(command *cli.Command) {
	command.OnUsageError = func(_ context.Context, _ *cli.Command, err error, _ bool) error { return err }
	command.ExitErrHandler = func(context.Context, *cli.Command, error) {}
	for _, child := range command.Commands {
		configure(child)
	}
}

// ValidateRaw rejects valued boolean switches, which Python v0.1 did not accept.
func ValidateRaw(args []string) error {
	for _, arg := range args {
		for _, flag := range []string{"--json=", "--require-zdr=", "--require-tee="} {
			if strings.HasPrefix(arg, flag) {
				return fmt.Errorf("%s does not take a value", strings.TrimSuffix(flag, "="))
			}
		}
	}
	return nil
}
