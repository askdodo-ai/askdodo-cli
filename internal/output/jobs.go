package output

import "strings"

func renderGeneration(payload map[string]any) string {
	conditions := object(payload["conditions"])
	results := maps(payload["results"])
	lines := []string{
		"Video generation · " + label(payload["generation_state"]),
		"Model  " + label(conditions["model"]) + " · " + label(conditions["duration_seconds"]) + "s · " + label(conditions["resolution"]) + " · outputs 1 · text only · no references",
	}
	rows := make([][]any, 0, len(results))
	for _, row := range results {
		rows = append(rows, []any{row["unit_usd"], row["total_usd"], conditions["budget_usd"], budget(row)})
	}
	lines = append(lines, table([]string{"Quoted unit USD", "Quoted total USD", "Budget USD", "Quote check"}, rows)...)
	lines = append(lines, "Price is not locked; this quote check is not a server-enforced spending cap.")
	lines = append(lines, "Submission attempted  "+label(payload["submission_attempted"])+" · submitted "+label(payload["submitted"])+" · prompt read "+label(payload["prompt_read"]))
	if payload["reason"] != nil {
		lines = append(lines, "Status  "+label(payload["reason"]))
	}
	if err := object(payload["error"]); len(err) > 0 {
		lines = append(lines, "API error  "+label(err["kind"])+" · "+label(err["code"])+" · HTTP "+label(err["http_status"]))
	}
	lines = append(lines, billingReferenceLines(payload)...)
	if payload["note"] != nil {
		lines = append(lines, label(payload["note"]))
	}
	recovery := object(payload["recovery"])
	if len(recovery) > 0 {
		lines = append(lines, "", "Local recovery ID  "+label(recovery["local_job_id"]), "Model  "+label(recovery["model"]), "Server queue UUID  "+label(recovery["queue_id"]), "Recovery saved  "+label(payload["recovery_saved"]), "Resume  "+label(recovery["status_command"]))
	}
	lines = append(lines, "", "Quote source  "+label(payload["quote_source"]), "Quote as of   "+label(payload["quote_fetched_at"]))
	if payload["submission_attempted"] == true {
		lines = append(lines, "Submission source  "+label(payload["source"]))
		if payload["fetched_at"] != nil {
			lines = append(lines, "Submission response as of  "+label(payload["fetched_at"]))
		}
	}
	return strings.Join(lines, "\n")
}

func renderJob(payload map[string]any) string {
	results := maps(payload["results"])
	rows := make([][]any, 0, len(results))
	for _, row := range results {
		rows = append(rows, []any{row["local_job_id"], row["model"], row["queue_id"], row["status"], row["saved_state"], row["retry_after_seconds"]})
	}
	lines := table([]string{"Local ID", "Model", "Queue UUID", "Server status", "Saved state", "Retry after seconds"}, rows)
	for _, row := range results {
		if row["status"] == "PROCESSING" {
			lines = append(lines, "PROCESSING is a successful status query; the video is not complete.")
		}
	}
	if payload["queue_id_candidate"] == true {
		lines = append(lines, "The saved idempotency UUID is an unconfirmed recovery candidate. A missing status does not establish that no charge occurred.")
	}
	if payload["reason"] != nil {
		lines = append(lines, label(payload["reason"]))
	}
	if err := object(payload["error"]); len(err) > 0 {
		lines = append(lines, "API error  "+label(err["kind"])+" · "+label(err["code"])+" · HTTP "+label(err["http_status"]))
	}
	if download := object(payload["download"]); len(download) > 0 {
		lines = append(lines, "Saved  "+label(download["path"])+" · "+label(download["bytes"])+" bytes")
	}
	lines = append(lines, billingReferenceLines(payload)...)
	if payload["note"] != nil {
		lines = append(lines, label(payload["note"]))
	}
	if payload["fetched_at"] != "" && payload["fetched_at"] != nil {
		lines = append(lines, "As of  "+label(payload["fetched_at"]))
	}
	return strings.Join(lines, "\n")
}

func renderLocalJobs(payload map[string]any) string {
	rows := make([][]any, 0)
	for _, row := range maps(payload["results"]) {
		rows = append(rows, []any{row["local_job_id"], row["model"], row["state"], row["updated_at"]})
	}
	lines := table([]string{"Local job ID", "Model", "Saved state", "Updated at"}, rows)
	if len(rows) == 0 {
		lines = append(lines, "No local recovery records.")
	}
	lines = append(lines, label(payload["note"]))
	return strings.Join(lines, "\n")
}
