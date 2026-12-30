package output

func renderQuote(payload map[string]any, results []map[string]any, conditions map[string]any) []string {
	lines := []string{
		"Authorized API quote · text to video · " + label(conditions["resolution"]) + " · " + label(conditions["duration_seconds"]) + "s · no references",
		"One output · no job submitted · future price is not locked",
	}
	if conditions["budget_usd"] != nil {
		lines = append(lines, "Budget  $"+label(conditions["budget_usd"]))
	}
	lines = append(lines, "")
	rows := make([][]any, 0, len(results))
	for _, row := range results {
		rows = append(rows, []any{row["id"], row["unit_usd"], row["credits"], budget(row), row["status"]})
	}
	lines = append(lines, table([]string{"Model", "Quote USD", "Credits", "Budget", "Status"}, rows)...)
	comparison := object(payload["comparison"])
	lines = append(lines, "")
	lines = append(lines, "Catalog  not comparable · "+label(comparison["reason"]))
	if comparison["catalog_default_estimate_usd"] != nil {
		lines = append(lines, "Catalog default estimate  $"+label(comparison["catalog_default_estimate_usd"])+" · diagnostic quote minus default $"+label(comparison["diagnostic_quote_minus_default_usd"]))
		defaults := object(comparison["catalog_default_conditions"])
		lines = append(lines, "Catalog defaults  "+label(defaults["aspect_ratio"])+" · audio "+label(defaults["audio"])+" · references "+label(defaults["references"])+" · extras "+label(defaults["extras"]))
	}
	if comparison["warning"] != nil {
		lines = append(lines, "Review  "+label(comparison["warning"]))
	}
	if comparison["fetched_at"] != nil {
		lines = append(lines, "Catalog source  "+label(comparison["source"]), "Catalog as of   "+label(comparison["fetched_at"]))
	}
	lines = append(lines, "Credential source  "+label(payload["credential_source"]))
	return lines
}
