package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"

	"github.com/askdodo-ai/askdodo-cli/internal/billing"
	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
)

// Usage reads are explicit, isolated operations. No inference, catalog preview,
// generation completion, or reference formatter invokes this function.
func executeUsage(ctx context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	credential, err := config.LoadCredential(inv.APIKeyFile)
	if err != nil {
		return 2, &commandError{2, err.Error(), "Choose one private API key source. Usage is limited to requests visible to that key; account balance is never read."}
	}
	client := billing.NewClient()
	var payload map[string]any
	switch inv.Usage.Operation {
	case "list":
		payload, err = client.List(ctx, credential.Secret(), inv.Usage.Filter)
	case "show":
		payload, err = client.Show(ctx, credential.Secret(), inv.Usage.RequestID)
	case "summary":
		payload, err = client.Summary(ctx, credential.Secret(), inv.Usage.Filter)
	default:
		return 2, &commandError{2, "Unknown usage operation.", "Run askdodo usage --help."}
	}
	if err != nil {
		return usageFailure(err)
	}
	payload["schema_version"] = 1
	payload["kind"] = "usage_" + inv.Usage.Operation
	payload["submitted"] = false
	payload["balance_accessed"] = false
	payload["billing_checked"] = true
	payload["complete"] = true
	code := 0
	switch inv.Usage.Operation {
	case "list":
		payload["single_page"] = true
		payload["auto_pagination"] = false
		payload["note"] = "One calling-key page in the displayed fixed UTC window. No automatic pagination, detail reads, inference, or account-balance request was performed."
	case "show":
		code = assessReceipt(payload, *inv.Usage)
	case "summary":
		payload["timezone"] = "UTC"
		payload["note"] = "Calling-key aggregates for this fixed UTC window. Amounts are observations, not a promise that every request has finished settling. Daily and monthly breakdowns remain available in JSON. No account balance was read."
		if !summaryKnown(payload) {
			payload["complete"] = false
			payload["reason"] = "Some aggregate amounts or breakdowns are unavailable. Missing data is not treated as zero."
			code = 3
		}
	}
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "Cannot write usage output.", "Repeat only this read if needed; do not replay inference or generation to recover billing information."}
	}
	return code, nil
}

func usageFailure(err error) (int, error) {
	code := 5
	hint := "Retry only the explicitly selected usage read; no inference or account balance was requested."
	var upstream *billing.Error
	if errors.As(err, &upstream) {
		switch upstream.Kind {
		case "invalid_request":
			code = 2
			hint = "Check the original UTC window and filters; cursors must retain the same original window."
		case "not_found":
			code = 3
			hint = "Check the confirmed server request UUID and selected key. A missing receipt does not prove that no charge occurred."
		case "authentication", "permission":
			hint = "Check the explicitly selected API key and account API access."
		case "rate_limit":
			if upstream.RetryAfterSeconds > 0 {
				hint = fmt.Sprintf("Retry this read after %d seconds; the command does not retry automatically.", upstream.RetryAfterSeconds)
			}
		}
	}
	return code, &commandError{code, err.Error(), hint}
}

func assessReceipt(payload map[string]any, opts commands.UsageOptions) int {
	totals, _ := payload["totals"].(map[string]any)
	result, _ := payload["result"].(map[string]any)
	payload["billing_request_id"] = opts.RequestID
	payload["billing_show_command"] = "askdodo usage show " + opts.RequestID
	known, _ := totals["amounts_known"].(bool)
	ledgerComplete, _ := totals["ledger_complete"].(bool)
	hasEntries, _ := totals["has_ledger_entries"].(bool)
	settled := payload["billing_status"] == "SETTLED"
	net, netKnown := receiptAmount(totals["net_usd"])
	netKnown = netKnown && known && ledgerComplete
	confirmed := settled && known && ledgerComplete && hasEntries && netKnown
	payload["complete"] = confirmed
	payload["reconciliation_status"] = "pending_or_unknown"
	payload["note"] = "Charged, refunded, and net amounts come from the selected request's ledger. Token usage and catalog estimates are not billing receipts. Missing fields are unknown; an empty ledger is not proof of a free request."
	if confirmed {
		payload["reconciliation_status"] = "confirmed"
	} else {
		payload["reason"] = "Settlement or ledger evidence is incomplete. Displayed amounts are provisional observations; do not claim the final charge or replay the original request."
	}
	// Keep the API's request/step status separate from reconciliation completeness.
	if result != nil {
		payload["request_status"] = result["status"]
	}
	comparison := map[string]any{"basis": "observed_net", "estimate_usd": nil, "net_minus_estimate_usd": nil, "budget_usd": nil, "net_minus_budget_usd": nil, "budget_remaining_usd": nil, "within_budget": nil, "final": confirmed}
	if confirmed {
		comparison["basis"] = "settled_ledger_net"
	}
	if opts.EstimateUSD != "" {
		estimate, ok := receiptAmount(opts.EstimateUSD)
		if ok {
			comparison["estimate_usd"] = decimalUSD(estimate)
			if netKnown {
				comparison["net_minus_estimate_usd"] = decimalUSD(new(big.Rat).Sub(net, estimate))
			}
		}
	}
	exceeds := false
	if opts.BudgetUSD != "" {
		budget, ok := receiptAmount(opts.BudgetUSD)
		if ok {
			comparison["budget_usd"] = decimalUSD(budget)
			if netKnown {
				exceeds = net.Cmp(budget) > 0
				comparison["net_minus_budget_usd"] = decimalUSD(new(big.Rat).Sub(net, budget))
				comparison["budget_remaining_usd"] = decimalUSD(new(big.Rat).Sub(budget, net))
				comparison["within_budget"] = !exceeds
			}
		}
	}
	payload["comparison"] = comparison
	if !confirmed {
		return 3
	}
	if exceeds {
		payload["reason"] = "The settled ledger net exceeds the supplied comparison budget. The budget did not impose a server-side spending cap."
		return 4
	}
	return 0
}

func receiptAmount(value any) (*big.Rat, bool) {
	raw, ok := value.(string)
	if !ok || raw == "" {
		return nil, false
	}
	amount, ok := new(big.Rat).SetString(raw)
	return amount, ok
}

func summaryKnown(payload map[string]any) bool {
	totals, ok := payload["totals"].(map[string]any)
	if !ok {
		return false
	}
	for _, name := range []string{"charged_microusd", "refunded_microusd", "net_microusd", "held_microusd", "request_count"} {
		if totals[name] == nil {
			return false
		}
	}
	for _, name := range []string{"daily", "monthly", "by_model"} {
		if payload[name] == nil {
			return false
		}
	}
	return true
}
