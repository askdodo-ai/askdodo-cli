package output

import "strings"

func renderDoctor(payload map[string]any) string {
	lines := []string{"Offline doctor · " + label(payload["version"]) + " · " + label(payload["platform"]), "Go runtime  " + label(payload["go_version"]), "Settings  " + label(payload["settings_path"]), ""}
	for _, row := range maps(payload["results"]) {
		lines = append(lines, label(row["name"])+"  "+label(row["status"])+" · "+label(row["message"]))
	}
	lines = append(lines, "", label(payload["note"]))
	return strings.Join(lines, "\n")
}
