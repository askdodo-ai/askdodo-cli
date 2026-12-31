package output

import (
	"math/big"
	"strings"
)

func renderUsage(payload map[string]any) string {
	switch payload["kind"] {
	case "usage_list":
		return renderUsageList(payload)
	case "usage_show":
		return renderUsageShow(payload)
	default:
		return renderUsageSummary(payload)
	}
}

func usageWindow(payload map[string]any) []string {
	conditions := object(payload["conditions"])
	lines := []string{"Scope  calling API key only · UTC", "Window  " + label(conditions["from"]) + " → " + label(conditions["to"])}
	for _, key := range []string{"model", "type", "status"} {
		if conditions[key] != nil {
			lines = append(lines, key+"  "+label(conditions[key]))
		}
	}
	return lines
}

func renderUsageList(payload map[string]any) string {
	lines := append([]string{"Usage · one page"}, usageWindow(payload)...)
	rows := make([][]any, 0)
	for _, row := range maps(payload["results"]) {
		rows = append(rows, []any{row["request_id"], row["model"], row["type"], row["status"], row["created_at"]})
	}
	lines = append(lines, table([]string{"Request UUID", "Model", "Type", "Status", "Created at UTC"}, rows)...)
	if len(rows) == 0 {
		lines = append(lines, "No matching requests on this page.")
	}
	if payload["more"] == true {
		lines = append(lines, "More pages are available. Use --json to obtain next_cursor; keep the original --from, --to, and filters. The terminal does not display the cursor.")
	}
	return usageFooter(lines, payload)
}

func renderUsageShow(payload map[string]any) string {
	request := object(payload["result"])
	totals := object(payload["totals"])
	lines := []string{"Usage · one server request", "Request UUID  " + label(payload["billing_request_id"]), "Model  " + label(request["model"]) + " · type " + label(request["type"]) + " · request status " + label(request["status"]), "Billing state  " + label(payload["billing_status"]) + " · reconciliation " + label(payload["reconciliation_status"])}
	lines = append(lines, table([]string{"Observed charged USD", "Observed refunded USD", "Observed net USD", "Held USD"}, [][]any{{totals["charged_usd"], totals["refunded_usd"], totals["net_usd"], totals["held_usd"]}})...)
	comparison := object(payload["comparison"])
	if comparison["estimate_usd"] != nil {
		lines = append(lines, "Estimate comparison  $"+label(comparison["estimate_usd"])+" · net minus estimate USD "+label(comparison["net_minus_estimate_usd"]))
	}
	if comparison["budget_usd"] != nil {
		lines = append(lines, "Budget comparison  $"+label(comparison["budget_usd"])+" · net minus budget USD "+label(comparison["net_minus_budget_usd"])+" · remaining USD "+label(comparison["budget_remaining_usd"])+" · within "+label(comparison["within_budget"]))
	}
	if comparison["final"] != true {
		lines = append(lines, "Comparisons are provisional. Pending or missing evidence is not a settled receipt or proof of zero charge.")
	}
	if usage := object(request["usage"]); len(usage) > 0 {
		lines = append(lines, "Reported unit usage  "+label(usage["quantity"])+" "+label(usage["unit"]))
		if usage["resolution"] != nil {
			lines = append(lines, "Resolution  "+label(usage["resolution"]))
		}
	}
	steps := maps(request["steps"])
	if len(steps) > 0 {
		rows := make([][]any, 0, len(steps))
		for _, step := range steps {
			tokens := object(step["tokens"])
			rows = append(rows, []any{step["sequence"], step["status"], tokens["source"], tokens["input"], tokens["output"], tokens["cache_read"], tokens["cache_write"]})
		}
		lines = append(lines, table([]string{"Step", "Status", "Token evidence", "Input", "Output", "Cache read", "Cache write"}, rows)...)
	}
	return usageFooter(lines, payload)
}

func renderUsageSummary(payload map[string]any) string {
	lines := append([]string{"Usage · UTC summary"}, usageWindow(payload)...)
	totals := object(payload["totals"])
	lines = append(lines, table([]string{"Requests", "Charged USD", "Refunded USD", "Net USD", "Held USD"}, [][]any{{totals["request_count"], aggregateUSD(totals, "charged"), aggregateUSD(totals, "refunded"), aggregateUSD(totals, "net"), aggregateUSD(totals, "held")}})...)
	rows := make([][]any, 0)
	for _, row := range maps(payload["by_model"]) {
		rows = append(rows, []any{row["model"], row["request_count"], aggregateUSD(row, "charged"), aggregateUSD(row, "refunded"), aggregateUSD(row, "net")})
	}
	lines = append(lines, table([]string{"Model", "Requests", "Charged USD", "Refunded USD", "Net USD"}, rows)...)
	if len(rows) == 0 {
		lines = append(lines, "No model rows in this window.")
	}
	lines = append(lines, "Daily and monthly arrays are preserved in --json output.")
	return usageFooter(lines, payload)
}

func usageFooter(lines []string, payload map[string]any) string {
	if payload["reason"] != nil {
		lines = append(lines, "Status  "+label(payload["reason"]))
	}
	if payload["note"] != nil {
		lines = append(lines, label(payload["note"]))
	}
	lines = append(lines, "As of  "+label(payload["fetched_at"]))
	return strings.Join(lines, "\n")
}

func aggregateUSD(row map[string]any, name string) any {
	if value := row[name+"_usd"]; value != nil {
		return value
	}
	raw, ok := row[name+"_microusd"].(string)
	if !ok {
		return nil
	}
	integer, ok := new(big.Int).SetString(raw, 10)
	if !ok {
		return nil
	}
	value := new(big.Rat).SetFrac(integer, big.NewInt(1000000)).FloatString(6)
	for strings.HasSuffix(value, "0") && len(value)-strings.IndexByte(value, '.')-1 > 2 {
		value = strings.TrimSuffix(value, "0")
	}
	return value
}

func billingReferenceLines(payload map[string]any) []string {
	if _, present := payload["billing_request_id"]; !present {
		return nil
	}
	lines := []string{}
	if payload["billing_request_id"] != nil {
		lines = append(lines, "Billing request UUID  "+label(payload["billing_request_id"]), "Inspect explicitly  "+label(payload["billing_show_command"]))
	}
	if payload["billing_reference_note"] != nil {
		lines = append(lines, label(payload["billing_reference_note"]))
	}
	return lines
}
