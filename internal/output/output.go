// Package output renders the same catalog payload used by JSON output.
package output

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Render returns human-readable output without a trailing newline.
func Render(payload map[string]any) string {
	switch payload["kind"] {
	case "batch_estimate", "batch_run", "batch_status", "batch_resume":
		return renderBatch(payload)
	case "config":
		return renderConfig(payload)
	case "doctor":
		return renderDoctor(payload)
	case "completion":
		return renderCompletion(payload)
	case "usage_list", "usage_show", "usage_summary":
		return renderUsage(payload)
	case "chat", "image_generation", "audio_speech":
		return renderModality(payload)
	case "image_job_status", "image_job_download":
		return renderImageJob(payload)
	case "video_generation":
		return renderGeneration(payload)
	case "local_jobs":
		return renderLocalJobs(payload)
	case "video_job_status", "video_job_download":
		return renderJob(payload)
	}

	results := maps(payload["results"])
	conditions := object(payload["conditions"])
	var lines []string
	switch payload["kind"] {
	case "video_quote":
		lines = renderQuote(payload, results, conditions)
	case "catalog_estimate":
		lines = renderEstimate(results, conditions)
	case "model_catalog":
		lines = renderCatalog(results)
	case "model_details":
		lines = renderDetails(results)
	case "privacy_claims":
		lines = renderPrivacy(results)
	default:
		return "Unknown output kind."
	}
	for _, row := range results {
		reasons := values(row["reasons"])
		if len(reasons) > 0 {
			parts := make([]string, 0, len(reasons))
			for _, reason := range reasons {
				parts = append(parts, label(reason))
			}
			lines = append(lines, label(row["id"])+"  "+strings.Join(parts, "; "))
		}
		if truthy(row["hint"]) {
			lines = append(lines, "Next  "+label(row["hint"]))
		}
	}
	if truthy(payload["note"]) {
		lines = append(lines, label(payload["note"]))
	}
	asOf := "As of   " + label(payload["fetched_at"])
	if truthy(payload["offline"]) {
		asOf += " · explicit offline snapshot"
	}
	lines = append(lines, "", "Source  "+label(payload["source"]), asOf)
	if complete, ok := payload["complete"].(bool); ok && !complete {
		lines = append(lines, "Incomplete: some candidates could not be fully assessed.")
	}
	return strings.Join(lines, "\n")
}

func renderEstimate(results []map[string]any, conditions map[string]any) []string {
	if conditions["type"] == "image" || conditions["type"] == "audio" {
		return renderMediaEstimate(results, conditions)
	}
	var lines []string
	lines = append(lines, renderConditions(conditions)...)
	lines = append(lines, "")
	if conditions["type"] == "video" {
		var groups []any
		for _, row := range results {
			found := false
			for _, seconds := range groups {
				if equal(seconds, row["seconds"]) {
					found = true
					break
				}
			}
			if !found {
				groups = append(groups, row["seconds"])
			}
		}
		for _, seconds := range groups {
			if len(groups) > 1 {
				lines = append(lines, label(seconds)+" seconds · independent alternatives")
			}
			var rows [][]any
			for _, row := range results {
				if equal(seconds, row["seconds"]) {
					rows = append(rows, []any{row["id"], row["unit_usd"], row["total_usd"], row["credits"], budget(row), row["status"]})
				}
			}
			lines = append(lines, table([]string{"Model", "Per clip USD", "Total USD", "Credits", "Budget", "Status"}, rows)...)
			if len(groups) > 1 {
				lines = append(lines, "")
			}
		}
	} else {
		var rows [][]any
		for _, row := range results {
			rows = append(rows, []any{row["id"], row["unit_usd"], row["total_usd"], budget(row), row["status"]})
		}
		lines = append(lines, table([]string{"Model", "Per request USD", "Total USD", "Budget", "Status"}, rows)...)
		for _, row := range results {
			if row["status"] == "estimated" {
				lines = append(lines, label(row["id"])+" rates per million tokens: input $"+label(row["input_usd_per_million_tokens"])+", output $"+label(row["output_usd_per_million_tokens"]))
			}
		}
	}
	return lines
}

func renderCatalog(results []map[string]any) []string {
	var lines []string
	textOnly := true
	for _, row := range results {
		if row["type"] != "text" {
			textOnly = false
		}
	}
	var rows [][]any
	if textOnly {
		for _, row := range results {
			rows = append(rows, []any{row["id"], row["zero_data_retention"], row["tee"], row["tools"], row["status"]})
		}
		lines = append(lines, table([]string{"Model", "ZDR", "TEE", "Tools", "Status"}, rows)...)
	} else {
		for _, row := range results {
			modes, exists := row["capabilities"]
			if !exists {
				modes = row["protocols"]
			}
			if modes == nil {
				modes = []any{}
			}
			rows = append(rows, []any{row["id"], row["type"], row["configuration_count"], modes, row["status"]})
		}
		lines = append(lines, table([]string{"Model", "Type", "Configurations", "Modes", "Status"}, rows)...)
	}
	return lines
}

func renderDetails(results []map[string]any) []string {
	var lines []string
	for _, row := range results {
		lines = append(lines, label(row["id"])+" · "+label(row["type"])+" · "+label(row["status"]))
		configs := maps(row["configurations"])
		if row["type"] == "text" {
			for _, configuration := range configs {
				spec := object(configuration["dodo"])
				lines = append(lines, "Protocols  "+label(spec["protocols"]),
					"Context  "+label(spec["context_window"])+" tokens · max output "+label(spec["max_output_tokens"]),
					"Tools  "+label(spec["tools"])+" · zero retention "+label(spec["zero_data_retention"])+" · TEE "+label(spec["tee"]))
			}
		} else if row["type"] == "image" || row["type"] == "audio" {
			lines = append(lines, renderMediaDetails(row["type"], configs)...)
		} else {
			var rows [][]any
			for _, item := range configs {
				durations := []any{}
				for _, tier := range maps(item["durations"]) {
					durations = append(durations, tier["duration_seconds"])
				}
				rows = append(rows, []any{item["capability"], item["input_kind"], item["resolution"], durations, object(object(item["parameters"])["audio"])["default"]})
			}
			lines = append(lines, table([]string{"Mode", "Input", "Resolution", "Seconds", "Audio default"}, rows)...)
			for number, item := range configs {
				params := object(item["parameters"])
				prefix := "Config " + strconv.Itoa(number+1)
				lines = append(lines, prefix+" aspect ratios  "+setting(params["aspect_ratio"]),
					prefix+" audio  "+setting(params["audio"]),
					prefix+" references  "+references(item))
			}
		}
	}
	return lines
}

func renderPrivacy(results []map[string]any) []string {
	var lines []string
	var rows [][]any
	for _, row := range results {
		rows = append(rows, []any{row["id"], row["zero_data_retention"], row["tee"], row["tools"], row["status"]})
	}
	lines = append(lines, table([]string{"Model", "Zero retention", "TEE", "Tools", "Status"}, rows)...)
	for _, row := range results {
		lines = append(lines, "Protocols  "+label(row["protocols"]))
		for _, key := range []string{"scope", "unverified"} {
			if truthy(row[key]) {
				lines = append(lines, strings.ToUpper(key[:1])+key[1:]+"  "+label(row[key]))
			}
		}
	}
	return lines
}

func clean(value string) string {
	return strings.Map(func(r rune) rune {
		// Python's original renderer excludes every Unicode category C.
		// Allowing only the other categories also removes unassigned runes.
		if unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z) {
			return r
		}
		return -1
	}, value)
}

func label(value any) string {
	switch typed := value.(type) {
	case nil:
		return "unknown"
	case bool:
		if typed {
			return "yes"
		}
		return "no"
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, clean(key)+": "+label(typed[key]))
		}
		return strings.Join(parts, "; ")
	}
	if items := values(value); items != nil {
		parts := make([]string, 0, len(items))
		for _, item := range items {
			parts = append(parts, label(item))
		}
		if len(parts) == 0 {
			return "none"
		}
		return strings.Join(parts, ", ")
	}
	return clean(fmt.Sprint(value))
}

func table(headers []string, rows [][]any) []string {
	widths := make([]int, len(headers))
	for index, header := range headers {
		widths[index] = utf8.RuneCountInString(header)
	}
	stringsRows := make([][]string, 0, len(rows))
	for _, row := range rows {
		cells := make([]string, len(headers))
		for index := range headers {
			cells[index] = label(row[index])
			if width := utf8.RuneCountInString(cells[index]); width > widths[index] {
				widths[index] = width
			}
		}
		stringsRows = append(stringsRows, cells)
	}
	format := func(cells []string) string {
		padded := make([]string, len(cells))
		for index, cell := range cells {
			padded[index] = cell + strings.Repeat(" ", widths[index]-utf8.RuneCountInString(cell))
		}
		return strings.TrimRight(strings.Join(padded, "  "), " ")
	}
	lines := []string{format(headers)}
	for _, row := range stringsRows {
		lines = append(lines, format(row))
	}
	return lines
}

func budget(row map[string]any) string {
	remaining := row["budget_remaining_usd"]
	if remaining == nil {
		return "—"
	}
	amount := clean(fmt.Sprint(remaining))
	negative := strings.HasPrefix(amount, "-")
	amount = strings.TrimPrefix(strings.TrimPrefix(amount, "-"), "+")
	// The domain emits fixed decimal strings, so preserve their full precision.
	if negative && strings.Trim(amount, "0.") != "" {
		return "$" + amount + " over"
	}
	return "$" + amount + " left"
}

func setting(parameter any) string {
	item, ok := parameter.(map[string]any)
	if !ok {
		return "unknown"
	}
	return label(item["values"]) + " (default " + label(item["default"]) + ")"
}

func references(configuration map[string]any) string {
	limits, ok := configuration["input_limits"].(map[string]any)
	if !ok {
		return "unknown"
	}
	parts := make([]string, 0, 3)
	for _, name := range []string{"reference_image", "reference_audio", "reference_video"} {
		title := strings.TrimPrefix(name, "reference_")
		item, ok := limits[name].(map[string]any)
		if !ok {
			parts = append(parts, title+": unknown")
			continue
		}
		status := "unknown"
		if required, ok := item["required"].(bool); ok {
			status = "optional"
			if required {
				status = "required"
			}
		}
		details := []string{status}
		for _, field := range [][2]string{{"min_count", "min"}, {"max_count", "max"}, {"max_duration_seconds", "max seconds"}} {
			if value, exists := item[field[0]]; exists {
				details = append(details, field[1]+" "+label(value))
			}
		}
		parts = append(parts, title+": "+strings.Join(details, ", "))
	}
	return strings.Join(parts, "; ")
}

func renderConditions(conditions map[string]any) []string {
	budgetText := ""
	if conditions["budget_usd"] != nil {
		budgetText = " · budget $" + label(conditions["budget_usd"])
	}
	if conditions["type"] == "video" {
		seconds := conditions["seconds"]
		duration := label(seconds) + "s"
		if items := values(seconds); items != nil {
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, label(item)+"s")
			}
			duration = strings.Join(parts, ", ")
		}
		sound := "off"
		if truthy(conditions["audio"]) {
			sound = "on"
		}
		return []string{"API estimate · text to video · " + label(conditions["resolution"]) + " · " + label(conditions["aspect_ratio"]) + " · sound " + sound + " · no references",
			label(conditions["clips"]) + " clips × " + duration + " · no extras" + budgetText}
	}
	return []string{"API estimate · text · uncached input and output · external tool fees excluded",
		label(conditions["requests"]) + " requests × " + label(conditions["input_tokens"]) + " input / " + label(conditions["output_tokens"]) + " output tokens" + budgetText}
}

func object(value any) map[string]any {
	if item, ok := value.(map[string]any); ok {
		return item
	}
	return map[string]any{}
}

func values(value any) []any {
	switch items := value.(type) {
	case []any:
		return items
	case []string:
		result := make([]any, len(items))
		for index, item := range items {
			result[index] = item
		}
		return result
	case []int:
		result := make([]any, len(items))
		for index, item := range items {
			result[index] = item
		}
		return result
	}
	return nil
}

func maps(value any) []map[string]any {
	if rows, ok := value.([]map[string]any); ok {
		return rows
	}
	var result []map[string]any
	for _, item := range values(value) {
		if row, ok := item.(map[string]any); ok {
			result = append(result, row)
		}
	}
	return result
}

func truthy(value any) bool {
	switch item := value.(type) {
	case nil:
		return false
	case bool:
		return item
	case string:
		return item != ""
	case []any:
		return len(item) > 0
	case []string:
		return len(item) > 0
	case map[string]any:
		return len(item) > 0
	default:
		return true
	}
}

func equal(left, right any) bool {
	return fmt.Sprint(left) == fmt.Sprint(right)
}
