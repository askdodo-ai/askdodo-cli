package output

import "strings"

func renderConfig(payload map[string]any) string {
	lines := []string{"Safe preferences · " + label(payload["operation"]), "File  " + label(payload["path"]), ""}
	rows := [][]any{}
	for _, row := range maps(payload["results"]) {
		rows = append(rows, []any{row["key"], row["value"], row["source"], row["environment"]})
	}
	lines = append(lines, table([]string{"Setting", "Value", "Source", "Environment"}, rows)...)
	lines = append(lines, "", label(payload["note"]))
	return strings.Join(lines, "\n")
}
