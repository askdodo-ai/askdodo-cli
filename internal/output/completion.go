package output

func renderCompletion(payload map[string]any) string {
	script, _ := payload["script"].(string)
	return script
}
