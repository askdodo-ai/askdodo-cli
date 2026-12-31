package output

import "strings"

func renderBatch(payload map[string]any) string {
	lines := []string{"Batch · " + label(payload["phase"])}
	if history := object(payload["submission_summary"]); len(history) > 0 {
		lines = append(lines, "Recorded batch history  attempted "+label(history["attempted_count"])+" · submitted "+label(history["submitted_count"])+" · uncertain "+label(history["uncertain_count"])+" · clearly unsubmitted "+label(history["not_submitted_count"]))
	}
	if payload["attempted_count"] != nil {
		lines = append(lines, "This invocation  attempted "+label(payload["attempted_count"])+" · submitted "+label(payload["submitted_count"])+" · uncertain "+label(payload["uncertain_count"]))
	}
	totals := object(payload["totals"])
	if len(totals) > 0 {
		lines = append(lines, "Estimated total USD  "+label(totals["estimated_usd"])+" · allocated item budgets USD "+label(totals["allocated_budget_usd"])+" · total budget USD "+label(totals["budget_usd"]))
	}
	rows := make([][]any, 0)
	for _, row := range maps(payload["results"]) {
		rows = append(rows, []any{row["id"], row["kind"], row["model"], row["status"], row["estimated_usd"], row["budget_usd"], row["exit_code"]})
	}
	lines = append(lines, table([]string{"Item", "Kind", "Model", "State", "Estimate USD", "Item budget USD", "Exit"}, rows)...)
	for _, row := range maps(payload["results"]) {
		if row["output"] != nil && row["output"] != "" {
			lines = append(lines, label(row["id"])+" output  "+label(row["output"]))
		}
		if row["result_file"] != nil && row["result_file"] != "" {
			lines = append(lines, label(row["id"])+" private result  "+label(row["result_file"]))
		}
		if row["billing_request_id"] != nil && row["billing_request_id"] != "" {
			lines = append(lines, label(row["id"])+" billing reference  "+label(row["billing_request_id"]))
		}
		if row["server_job_id"] != nil && row["server_job_id"] != "" {
			lines = append(lines, label(row["id"])+" server job  "+label(row["server_job_id"]))
		}
		if row["reason"] != nil && row["reason"] != "" {
			lines = append(lines, label(row["id"])+"  "+label(row["reason"]))
		}
	}
	if payload["reason"] != nil {
		lines = append(lines, "Status  "+label(payload["reason"]))
	}
	if payload["note"] != nil {
		lines = append(lines, label(payload["note"]))
	}
	return strings.Join(lines, "\n")
}
