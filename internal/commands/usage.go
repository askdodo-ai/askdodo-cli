package commands

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/askdodo-ai/askdodo-cli/internal/billing"
	"github.com/askdodo-ai/askdodo-cli/internal/catalog"
	"github.com/urfave/cli/v3"
)

// UsageOptions describes an explicit read of the calling API key's receipts.
type UsageOptions struct {
	Operation, RequestID, EstimateUSD, BudgetUSD string
	Filter                                       billing.Filter
}

func usageCommand(handler Handler) *cli.Command {
	return &cli.Command{
		Name: "usage", Usage: "Explicitly read this API key's usage and ledger; never reads account balance",
		Commands: []*cli.Command{usageReadCommand("list", handler), usageReadCommand("show", handler), usageReadCommand("summary", handler)},
		Action: func(context.Context, *cli.Command) error {
			return fmt.Errorf("choose usage list, usage show, or usage summary")
		},
	}
}

func usageReadCommand(operation string, handler Handler) *cli.Command {
	flags := []cli.Flag{&cli.StringFlag{Name: "api-key-file", Usage: "Private API key file; conflicts with ASKDODO_API_KEY"}}
	argsUsage := ""
	switch operation {
	case "list", "summary":
		flags = append(flags,
			&cli.StringFlag{Name: "from", Usage: "Inclusive original UTC window start (ISO 8601)"},
			&cli.StringFlag{Name: "to", Usage: "Exclusive original UTC window end (ISO 8601)"},
			&cli.StringFlag{Name: "model", Usage: "Exact model filter"},
			&cli.StringFlag{Name: "type", Usage: "Usage type, for example TEXT, IMAGE, VIDEO, or AUDIO"},
			&cli.StringFlag{Name: "status", Usage: "Request status, for example COMPLETED"},
		)
		if operation == "list" {
			flags = append(flags, &cli.IntFlag{Name: "limit", Value: 20, Config: cli.IntegerConfig{Base: 10}, Usage: "One page size; no automatic traversal"}, &cli.StringFlag{Name: "cursor", Usage: "Opaque next-page cursor; requires the same original --from and --to and filters"})
		}
	case "show":
		argsUsage = "REQUEST_ID"
		flags = append(flags, &cli.StringFlag{Name: "estimate-usd", Usage: "Compare observed net USD with this original estimate"}, &cli.StringFlag{Name: "budget-usd", Usage: "Compare settled net USD with this budget; does not set a spending cap"})
	}
	return &cli.Command{
		Name: operation, Usage: map[string]string{"list": "Read one fixed-window usage page", "show": "Read one server request and reconcile its ledger", "summary": "Read UTC totals and model breakdowns for this API key"}[operation], ArgsUsage: argsUsage, Flags: flags,
		Action: func(ctx context.Context, command *cli.Command) error {
			inv, err := usageInvocation(command, operation)
			if err != nil {
				return err
			}
			return handler(ctx, inv)
		},
	}
}

func usageInvocation(command *cli.Command, operation string) (Invocation, error) {
	if err := rejectOffline(command); err != nil {
		return Invocation{}, err
	}
	opts := UsageOptions{Operation: operation}
	for _, name := range []string{"api-key-file", "from", "to", "model", "type", "status", "cursor"} {
		if command.IsSet(name) && strings.TrimSpace(command.String(name)) == "" {
			return Invocation{}, fmt.Errorf("--%s must not be empty", name)
		}
	}
	if operation == "show" {
		if command.Args().Len() != 1 {
			return Invocation{}, fmt.Errorf("usage show requires one confirmed server request UUID")
		}
		identifier, err := billing.NormalizeRequestID(command.Args().First())
		if err != nil {
			return Invocation{}, err
		}
		opts.RequestID = identifier
		opts.EstimateUSD, err = usageMoney(command, "estimate-usd")
		if err != nil {
			return Invocation{}, err
		}
		opts.BudgetUSD, err = usageMoney(command, "budget-usd")
		if err != nil {
			return Invocation{}, err
		}
	} else {
		if command.Args().Len() != 0 {
			return Invocation{}, fmt.Errorf("usage %s takes no positional arguments", operation)
		}
		filter := billing.Filter{From: command.String("from"), To: command.String("to"), Model: command.String("model"), Type: command.String("type"), Status: command.String("status"), Limit: 20}
		if operation == "list" {
			filter.Limit = command.Int("limit")
			if filter.Limit <= 0 {
				return Invocation{}, fmt.Errorf("--limit must be positive; omit it to use 20")
			}
			filter.Cursor = command.String("cursor")
		}
		normalized, err := billing.NormalizeFilter(filter, time.Now().UTC())
		if err != nil {
			return Invocation{}, err
		}
		opts.Filter = normalized
	}
	return Invocation{JSON: command.Bool("json"), APIKeyFile: command.String("api-key-file"), Usage: &opts}, nil
}

func usageMoney(command *cli.Command, name string) (string, error) {
	if !command.IsSet(name) {
		return "", nil
	}
	amount, err := budgetValue(command.String(name))
	if err != nil {
		return "", err
	}
	validation := defaults("price", "video")
	validation.IDs = []string{"receipt"}
	validation.BudgetUSD = amount
	if err := catalog.ValidateOptions(validation); err != nil {
		return "", err
	}
	return amount, nil
}
