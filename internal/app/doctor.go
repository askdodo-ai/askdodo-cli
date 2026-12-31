package app

import (
	"context"
	"io"
	"runtime"

	"github.com/askdodo-ai/askdodo-cli/internal/commands"
	"github.com/askdodo-ai/askdodo-cli/internal/config"
	"github.com/askdodo-ai/askdodo-cli/internal/version"
)

func executeDoctor(_ context.Context, inv commands.Invocation, stdout io.Writer) (int, error) {
	checks := []map[string]any{{"name": "runtime", "status": "ok", "message": "Local executable runtime and platform are available."}}
	path, locationErr := config.SettingsPath()
	defaults, preferenceErr := config.LoadDefaults()
	code := 0
	if locationErr != nil {
		code = 3
		checks = append(checks, map[string]any{"name": "preferences", "status": "warning", "message": "No default user configuration directory is available. Anonymous commands retain built-in defaults; ASKDODO_CONFIG_DIR can select a preferences directory."})
	} else if preferenceErr != nil {
		code = 3
		checks = append(checks, map[string]any{"name": "preferences", "status": "warning", "message": preferenceErr.Error()})
	} else if defaults.FilePresent {
		checks = append(checks, map[string]any{"name": "preferences", "status": "ok", "message": "The preferences file and explicit safe environment overrides passed local validation."})
	} else {
		checks = append(checks, map[string]any{"name": "preferences", "status": "ok", "message": "No preferences file is required. Built-in defaults and validated safe environment overrides remain available."})
	}
	checks = append(checks, map[string]any{"name": "credentials", "status": "not_checked", "message": "Credential environment contents and key files were not inspected."}, map[string]any{"name": "network", "status": "not_checked", "message": "Offline inspection only; no catalog, account, balance, or inference request was sent."})
	payload := map[string]any{"schema_version": 1, "kind": "doctor", "complete": code == 0, "offline": true, "submitted": false, "credential_accessed": false, "network_accessed": false, "version": version.Version, "go_version": runtime.Version(), "platform": runtime.GOOS + "/" + runtime.GOARCH, "settings_path": path, "results": checks, "note": "Doctor checks local non-sensitive setup only. It does not establish API access, credentials, provider health, or account balance."}
	return writeLocalResult(inv, stdout, payload, code)
}
