package commands

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/urfave/cli/v3"
)

var integerPattern = regexp.MustCompile(`^[+-]?[0-9]+(?:_[0-9]+)*$`)
var decimalPattern = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func enum(value string, choices ...string) error {
	for _, choice := range choices {
		if value == choice {
			return nil
		}
	}
	return fmt.Errorf("invalid value %q (choose %s)", value, strings.Join(choices, ", "))
}

func count(value string, positive bool) (json.Number, error) {
	value = strings.TrimSpace(value)
	if len(value) > 1000 || !integerPattern.MatchString(value) {
		return "", fmt.Errorf("workload must be a decimal integer")
	}
	number, ok := new(big.Int).SetString(strings.ReplaceAll(value, "_", ""), 10)
	if !ok {
		return "", fmt.Errorf("workload must be a decimal integer")
	}
	if number.Sign() < 0 || (positive && number.Sign() == 0) {
		if positive {
			return "", fmt.Errorf("workload must be positive")
		}
		return "", fmt.Errorf("workload must be nonnegative")
	}
	ceiling := new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)
	if number.Cmp(ceiling) >= 0 {
		return "", fmt.Errorf("workload exceeds supported size (<10^30)")
	}
	return json.Number(number.String()), nil
}

func invocation(cmd *cli.Command, operation, kind string) (Invocation, error) {
	opts := defaults(operation, kind)
	if kind == "" {
		opts.Type = cmd.String("type")
	}
	opts.IDs = cmd.Args().Slice()
	if len(opts.IDs) == 0 && opts.Type != "all" && (operation == "price" || operation == "show" || operation == "privacy") {
		selected, err := config.DefaultModel(opts.Type)
		if err != nil {
			return Invocation{}, err
		}
		if selected != "" {
			opts.IDs = []string{selected}
		}
	}
	opts.Search = cmd.String("search")
	opts.RequireZDR = cmd.Bool("require-zdr")
	opts.RequireTEE = cmd.Bool("require-tee")
	if err := validateIDs(opts); err != nil {
		return Invocation{}, err
	}
	if (opts.RequireZDR || opts.RequireTEE) && opts.Type != "text" {
		return Invocation{}, fmt.Errorf("privacy filters require --type text")
	}
	if operation == "price" || operation == "compare" {
		if err := pricingOptions(cmd, &opts); err != nil {
			return Invocation{}, err
		}
	}
	// Validate amounts before the application performs any network request.
	if err := catalog.ValidateOptions(opts); err != nil {
		return Invocation{}, err
	}
	inv := Invocation{
		Options:          opts,
		JSON:             cmd.Bool("json"),
		CatalogFile:      cmd.String("catalog-file"),
		CatalogSource:    cmd.String("catalog-source"),
		CatalogFetchedAt: cmd.String("catalog-fetched-at"),
		CatalogFileSet:   cmd.IsSet("catalog-file"),
	}
	if opts.Type == "audio" && (operation == "price" || operation == "compare") {
		input, err := mediaInput(cmd)
		if err != nil {
			return Invocation{}, err
		}
		inv.MediaInput = input
	}
	if inv.CatalogFileSet && strings.TrimSpace(inv.CatalogFile) == "" {
		return Invocation{}, fmt.Errorf("--catalog-file must be a nonempty file path")
	}
	if !inv.CatalogFileSet && (inv.CatalogSource != "" || inv.CatalogFetchedAt != "") {
		return Invocation{}, fmt.Errorf("--catalog-source and --catalog-fetched-at require --catalog-file")
	}
	return inv, nil
}

func validateIDs(opts catalog.Options) error {
	if opts.Command == "models" && len(opts.IDs) > 0 {
		return fmt.Errorf("use models show ID to inspect one model")
	}
	if opts.Command == "show" && opts.Search != "" {
		return fmt.Errorf("--search cannot be combined with models show")
	}
	if (opts.Command == "show" || opts.Command == "privacy" || opts.Command == "price") && len(opts.IDs) != 1 {
		return fmt.Errorf("%s requires exactly one model ID", opts.Command)
	}
	if opts.Command == "compare" && len(opts.IDs) < 2 {
		return fmt.Errorf("compare requires at least two model IDs")
	}
	seen := map[string]bool{}
	for _, id := range opts.IDs {
		if id == "" || seen[id] {
			return fmt.Errorf("model IDs must be nonempty and must not be repeated")
		}
		seen[id] = true
	}
	return nil
}

func pricingOptions(cmd *cli.Command, opts *catalog.Options) error {
	opts.BudgetUSD = cmd.String("budget-usd")
	if cmd.IsSet("budget-usd") && opts.BudgetUSD == "" {
		return fmt.Errorf("--budget-usd requires a decimal USD amount")
	}
	if cmd.IsSet("budget-usd") {
		var err error
		opts.BudgetUSD, err = budgetValue(opts.BudgetUSD)
		if err != nil {
			return err
		}
	}
	if opts.Type == "image" || opts.Type == "audio" {
		var err error
		opts.Requests, err = count(cmd.String("requests"), true)
		if err != nil {
			return err
		}
		if opts.Type == "image" {
			opts.Resolution = cmd.String("resolution")
		} else {
			opts.Voice = cmd.String("voice")
			opts.Format = cmd.String("format")
		}
		return nil
	}
	if opts.Type == "video" {
		opts.Resolution = cmd.String("resolution")
		opts.AspectRatio = cmd.String("aspect-ratio")
		opts.Audio = cmd.String("audio") == "on"
		opts.Seconds = cmd.IntSlice("seconds")
		var err error
		opts.Clips, err = count(cmd.String("clips"), true)
		return err
	}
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
	return nil
}

// budgetValue preserves the original Python parser's input limits in addition
// to catalog.ValidateOptions' shared monetary validation. Decimal accepted
// underscores, whitespace, and signed zero; the normalized value remains exact.
func budgetValue(raw string) (string, error) {
	if len([]rune(raw)) > 100 {
		return "", fmt.Errorf("USD amount is too large or precise")
	}
	value := strings.ReplaceAll(strings.TrimSpace(raw), "_", "")
	if !decimalPattern.MatchString(value) {
		return "", fmt.Errorf("budget must be a finite nonnegative decimal USD amount")
	}
	coefficient := strings.TrimLeft(value, "+-")
	exponent := 0
	if position := strings.IndexAny(coefficient, "eE"); position >= 0 {
		parsed, err := strconv.Atoi(coefficient[position+1:])
		if err != nil || parsed < -200 || parsed > 200 {
			return "", fmt.Errorf("USD amount is too large or precise")
		}
		exponent = parsed
		coefficient = coefficient[:position]
	}
	if position := strings.IndexByte(coefficient, '.'); position >= 0 {
		exponent -= len(coefficient) - position - 1
		coefficient = coefficient[:position] + coefficient[position+1:]
	}
	digits := strings.TrimLeft(coefficient, "0")
	adjusted := exponent
	if digits != "" {
		adjusted += len(digits) - 1
	}
	if exponent < -100 || exponent > 100 || adjusted > 30 {
		return "", fmt.Errorf("USD amount is too large or precise")
	}
	return value, nil
}

// ValidateRaw keeps credentials out of arguments and validates boolean syntax.
// Preference flags allow explicit false so they can override configured true.
func ValidateRaw(args []string) error {
	for _, arg := range args {
		for _, name := range []string{"--api-key", "--key", "--token", "--authorization"} {
			if arg == name || strings.HasPrefix(arg, name+"=") {
				return fmt.Errorf("inline API key arguments are not supported; use ASKDODO_API_KEY or --api-key-file")
			}
		}
		for _, flag := range []string{"--json=", "--require-zdr=", "--require-tee="} {
			if strings.HasPrefix(arg, flag) {
				value := strings.TrimPrefix(arg, flag)
				if value != "true" && value != "false" {
					return fmt.Errorf("%s requires true or false when given a value", strings.TrimSuffix(flag, "="))
				}
			}
		}
		for _, flag := range []string{"--version=", "--execute=", "--accept-price-change=", "--prompt-stdin=", "--text-stdin="} {
			if strings.HasPrefix(arg, flag) {
				return fmt.Errorf("%s does not take a value", strings.TrimSuffix(flag, "="))
			}
		}
	}
	return nil
}
