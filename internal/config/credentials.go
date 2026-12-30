// Package config loads credentials only for explicitly authorized API commands.
package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const keyEnvironment = "ASKDODO_API_KEY"
const maxKeyBytes = 16 * 1024

// Credential redacts its value when formatted and never serializes the secret.
type Credential struct {
	key    string
	Source string
}

func (credential Credential) String() string   { return "[redacted credential]" }
func (credential Credential) GoString() string { return credential.String() }

// Secret returns the authorization value solely for the HTTP quote client.
func (credential Credential) Secret() string { return credential.key }

// LoadCredential selects a process environment key, an explicit file, or the
// documented default file. An explicit file and a nonempty environment conflict;
// silently ignoring the chosen file could quote under the wrong account.
func LoadCredential(explicitFile string) (Credential, error) {
	environment := os.Getenv(keyEnvironment)
	if environment != "" {
		if explicitFile != "" {
			return Credential{}, fmt.Errorf("ASKDODO_API_KEY and --api-key-file conflict; choose one credential source")
		}
		key, err := validateKey(environment)
		if err != nil {
			return Credential{}, fmt.Errorf("ASKDODO_API_KEY must contain one nonempty API key without whitespace or control characters")
		}
		return Credential{key: key, Source: "environment"}, nil
	}
	path := explicitFile
	source := "explicit_file"
	if path == "" {
		directory, err := os.UserConfigDir()
		if err != nil {
			return Credential{}, fmt.Errorf("cannot locate the user configuration directory; use --api-key-file")
		}
		path = filepath.Join(directory, "askdodo", "api-key")
		source = "default_file"
	}
	key, err := readKeyFile(path)
	if err != nil {
		return Credential{}, err
	}
	return Credential{key: key, Source: source}, nil
}

func validateKey(value string) (string, error) {
	if value == "" || len(value) > 4096 {
		return "", fmt.Errorf("invalid key")
	}
	if strings.ContainsAny(value, "{}[]\"'`") {
		return "", fmt.Errorf("invalid key")
	}
	for _, name := range []string{"ASKDODO_API_KEY=", "API_KEY=", "OPENAI_API_KEY="} {
		if strings.HasPrefix(value, name) {
			return "", fmt.Errorf("invalid key")
		}
	}
	for _, char := range value {
		if char < '!' || char > '~' {
			return "", fmt.Errorf("invalid key")
		}
	}
	return value, nil
}

func readKeyFile(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("cannot resolve the selected API key file")
	}
	if err := rejectSymlinks(absolute); err != nil {
		return "", err
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("no API key file is available; set ASKDODO_API_KEY or select --api-key-file")
		}
		return "", fmt.Errorf("cannot inspect the selected API key file")
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("API key file must be a regular file")
	}
	if info.Size() > maxKeyBytes {
		return "", fmt.Errorf("API key file exceeds the allowed size")
	}
	if err := checkPermissions(info); err != nil {
		return "", err
	}
	file, err := os.Open(absolute)
	if err != nil {
		return "", fmt.Errorf("cannot read the selected API key file")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", fmt.Errorf("API key file changed while opening; retry with a stable file")
	}
	if err := checkPermissions(opened); err != nil {
		return "", err
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxKeyBytes+1))
	if err != nil || len(raw) > maxKeyBytes {
		return "", fmt.Errorf("cannot read API key file within the allowed size")
	}
	value := string(raw)
	if strings.HasSuffix(value, "\r\n") {
		value = strings.TrimSuffix(value, "\r\n")
	} else if strings.HasSuffix(value, "\n") {
		value = strings.TrimSuffix(value, "\n")
	}
	key, err := validateKey(value)
	if err != nil {
		return "", fmt.Errorf("API key file must contain one nonempty API key, not JSON or shell configuration")
	}
	return key, nil
}

func rejectSymlinks(path string) error {
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("no API key file is available; set ASKDODO_API_KEY or select --api-key-file")
			}
			return fmt.Errorf("cannot inspect the selected API key file path")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("API key file and its parent directories must not be symbolic links")
		}
		parent := filepath.Dir(current)
		if parent == current {
			return nil
		}
	}
}
