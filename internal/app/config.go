package app

import (
	"context"
	"io"

	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
)

func executeConfig(_ context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	directory, err := config.SettingsDir()
	if err != nil {
		return 2, &commandError{2, err.Error(), "Select ASKDODO_CONFIG_DIR for non-sensitive preferences; credentials keep their separate location."}
	}
	store, err := config.NewSettingsStore(directory)
	if err != nil {
		return 5, &commandError{5, err.Error(), "Existing settings were retained."}
	}
	created := false
	switch inv.Config.Operation {
	case "init":
		created, err = store.Init()
	case "set":
		err = store.Set(inv.Config.Key, inv.Config.Value)
	case "list":
	default:
		return 2, &commandError{2, "Unknown config operation.", "Choose config init, config set, or config list."}
	}
	if err != nil {
		code := 5
		if config.SettingsErrorKind(err) == "invalid" {
			code = 2
		}
		return code, &commandError{code, err.Error(), "No unsafe setting was accepted or displayed. Fix the preferences document or use doctor for offline diagnostics."}
	}
	defaults, err := config.LoadDefaults()
	if err != nil {
		return 2, &commandError{2, err.Error(), "The file operation completed, but an environment override or existing preference is invalid. Inspect the documented safe settings."}
	}
	rows := []map[string]any{}
	for _, spec := range config.SettingSpecs() {
		value, source, found := defaults.Get(spec.Key)
		if !found {
			value, source = spec.Builtin, "builtin"
		}
		var shown any
		if value != "" {
			shown = value
		}
		rows = append(rows, map[string]any{"key": spec.Key, "value": shown, "source": source, "environment": spec.Environment})
	}
	payload := map[string]any{"schema_version": 1, "kind": "config", "operation": inv.Config.Operation, "complete": true, "offline": true, "submitted": false, "credential_accessed": false, "path": store.Path(), "created": created, "results": rows, "note": "Non-sensitive defaults only. Explicit command arguments override safe environment values, then file preferences, then built-in defaults. Credentials and payment consent are never preferences."}
	return writeLocalResult(inv, stdout, payload, 0)
}
func writeLocalResult(inv commands.Invocation, stdout io.Writer, payload map[string]any, code int) (int, error) {
	if err := writeResult(stdout, payload, inv.JSON); err != nil {
		return 5, &commandError{5, "Cannot write local command output.", "No network request or paid operation was performed."}
	}
	return code, nil
}
