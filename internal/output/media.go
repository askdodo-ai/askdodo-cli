package output

func renderMediaEstimate(results []map[string]any, conditions map[string]any) []string {
	lines := []string{}
	budgetText := ""
	if conditions["budget_usd"] != nil {
		budgetText = " · budget $" + label(conditions["budget_usd"])
	}
	if conditions["type"] == "image" {
		lines = append(lines, "API estimate · text to image · "+label(conditions["resolution"])+" · default controls · no references",
			label(conditions["requests"])+" independent requests × 1 image · no extras"+budgetText, "")
		rows := [][]any{}
		for _, row := range results {
			rows = append(rows, []any{row["id"], row["unit_usd"], row["total_usd"], row["credits"], budget(row), row["status"]})
		}
		return append(lines, table([]string{"Model", "Per image USD", "Total USD", "Credits", "Budget", "Status"}, rows)...)
	}
	lines = append(lines, "API estimate · text to speech · "+label(conditions["code_points"])+" Unicode code points per request · no references",
		label(conditions["requests"])+" independent requests · per-request minimum/rounding applied"+budgetText, "")
	rows := [][]any{}
	for _, row := range results {
		rows = append(rows, []any{row["id"], row["unit_usd"], row["total_usd"], row["credits"], row["voice"], row["format"], row["billed_characters"], budget(row), row["status"]})
	}
	lines = append(lines, table([]string{"Model", "Per request USD", "Total USD", "Credits", "Voice", "Format", "Billed chars", "Budget", "Status"}, rows)...)
	return append(lines, "Voice and format defaults can differ by model; the same private text is counted locally and never uploaded.")
}
func renderMediaDetails(kind any, configs []map[string]any) []string {
	lines := []string{}
	if kind == "image" {
		rows := [][]any{}
		for _, row := range configs {
			price := object(row["pricing"])
			rows = append(rows, []any{row["capability"], row["input_kind"], row["size"], row["output_count"], price["price_microusd"], price["unit"]})
		}
		lines = append(lines, table([]string{"Mode", "Input", "Size", "Outputs", "Published rate", "Unit"}, rows)...)
		return append(lines, "Each configuration is separate. A supported size/control does not establish a price for another configuration.")
	}
	for _, row := range configs {
		lines = append(lines, "Capability  "+label(row["capability"]), "Voices  "+label(row["voices"])+" · default "+label(row["default_voice"]),
			"Formats  "+label(row["response_formats"])+" · default "+label(row["default_response_format"]),
			"Languages  "+label(row["languages"])+" · max input characters "+label(row["max_input_chars"]))
		price := object(row["pricing"])
		rule := object(price["billing_rule"])
		lines = append(lines, "Published rate  "+label(price["price_microusd"])+" "+label(price["unit"]),
			"Billing  "+label(price["billing"])+" · step "+label(rule["step"])+" "+label(rule["step_unit"])+" · minimum steps "+label(rule["min_steps"])+" · "+label(rule["rounding"]))
	}
	return append(lines, "Discovery includes audio capabilities; this CLI's anonymous audio pricing supports text-to-speech only.")
}
