package output

import "strings"

func renderModality(payload map[string]any) string {
	conditions := object(payload["conditions"])
	title := map[string]string{"chat": "Chat", "image_generation": "Image generation", "audio_speech": "Speech"}[label(payload["kind"])]
	lines := []string{title + " · " + label(payload["phase"]), "Model  " + label(conditions["model"]) + " · count 1"}
	switch payload["kind"] {
	case "chat":
		lines = append(lines, "Estimated local user-input tokens  "+label(conditions["input_tokens"])+" · maximum output tokens "+label(conditions["max_tokens"]), "Token method  "+label(conditions["input_token_method"]), label(conditions["input_token_scope"]), "Protocol  chat_completions · non-streaming · no tools", "Declared privacy  zero retention "+label(conditions["zero_data_retention"])+" · TEE "+label(conditions["tee"]))
	case "image_generation":
		lines = append(lines, "Resolution  "+label(conditions["resolution"])+" · no reference media")
	case "audio_speech":
		lines = append(lines, "Voice  "+label(conditions["voice"])+" · format "+label(conditions["format"]), "Code points  "+label(conditions["code_points"])+" · billed characters "+label(conditions["billed_characters"]))
	}
	rows := make([][]any, 0)
	for _, row := range maps(payload["results"]) {
		rows = append(rows, []any{row["unit_usd"], row["total_usd"], conditions["budget_usd"], budget(row)})
	}
	lines = append(lines, table([]string{"Estimated unit USD", "Estimated total USD", "Budget USD", "Budget check"}, rows)...)
	lines = append(lines, "Estimate is not locked and does not impose a hard spending cap.", "Credentials accessed  "+label(payload["credential_accessed"])+" · input read locally "+label(payload["input_read"])+" · upload "+label(payload["input_uploaded"])+" · submitted "+label(payload["submitted"]))
	if payload["reason"] != nil {
		lines = append(lines, "Status  "+label(payload["reason"]))
	}
	if response := object(payload["response"]); len(response) > 0 {
		lines = append(lines, "", "Provider response ID  "+label(response["id"])+" · model "+label(response["model"])+" · finish "+label(response["finish_reason"]))
		if response["text"] != "" && response["text"] != nil {
			lines = append(lines, displayText(response["text"]))
		}
		if response["refusal"] != "" && response["refusal"] != nil {
			lines = append(lines, "Refusal  "+displayText(response["refusal"]))
		}
		if usage := object(response["usage"]); len(usage) > 0 {
			lines = append(lines, "Reported tokens  input "+label(usage["input_tokens"])+" · output "+label(usage["output_tokens"])+" · total "+label(usage["total_tokens"]))
		}
		if comparison := object(response["input_usage_comparison"]); len(comparison) > 0 {
			lines = append(lines, "Input comparison  local estimate "+label(comparison["estimated_local_user_input_tokens"])+" · reported "+label(comparison["reported_input_tokens"])+" · difference "+label(comparison["reported_minus_estimated_tokens"]))
			if comparison["warning"] != nil {
				lines = append(lines, "Review  "+label(comparison["warning"]))
			}
		}
	}
	if output := object(payload["output"]); len(output) > 0 {
		lines = append(lines, "Saved  "+label(output["path"])+" · "+label(output["bytes"])+" bytes")
	}
	if recovery := object(payload["recovery"]); len(recovery) > 0 {
		lines = append(lines, "Local recovery ID  "+label(recovery["local_job_id"]), "Server image job ID  "+label(recovery["job_id"]), "Resume  "+label(recovery["status_command"]))
	}
	if err := object(payload["error"]); len(err) > 0 {
		lines = append(lines, "API error  "+label(err["kind"])+" · "+label(err["code"]))
	}
	lines = append(lines, billingReferenceLines(payload)...)
	if payload["note"] != nil {
		lines = append(lines, label(payload["note"]))
	}
	lines = append(lines, "", "Estimate source  "+label(payload["estimate_source"]), "Estimate as of   "+label(payload["estimate_fetched_at"]))
	return strings.Join(lines, "\n")
}

func displayText(value any) string {
	// Preserve useful answer line breaks while removing terminal escape/control
	// characters and invisible direction controls from each untrusted line.
	text, ok := value.(string)
	if !ok {
		return label(value)
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = clean(line)
	}
	return strings.Join(lines, "\n")
}

func renderImageJob(payload map[string]any) string {
	rows := make([][]any, 0)
	for _, row := range maps(payload["results"]) {
		rows = append(rows, []any{row["local_job_id"], row["model"], row["job_id"], row["status"], row["job_complete"], row["retry_after_seconds"]})
	}
	lines := table([]string{"Local ID", "Model", "Image job ID", "Server status", "Complete", "Retry after seconds"}, rows)
	if payload["reason"] != nil {
		lines = append(lines, label(payload["reason"]))
	}
	if output := object(payload["download"]); len(output) > 0 {
		lines = append(lines, "Saved  "+label(output["path"])+" · "+label(output["bytes"])+" bytes")
	}
	if err := object(payload["error"]); len(err) > 0 {
		lines = append(lines, "API error  "+label(err["kind"])+" · "+label(err["code"]))
	}
	lines = append(lines, billingReferenceLines(payload)...)
	if payload["note"] != nil {
		lines = append(lines, label(payload["note"]))
	}
	return strings.Join(lines, "\n")
}
