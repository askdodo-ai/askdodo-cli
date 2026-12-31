package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"unicode/utf8"
)

const settingsName = "settings.json"
const maxSettingsBytes = 32 * 1024

type SettingsStore struct{ directory string }

func NewSettingsStore(directory string) (*SettingsStore, error) {
	if directory == "" {
		return nil, settingsFailure("unavailable")
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, settingsFailure("unavailable")
	}
	return &SettingsStore{directory: absolute}, nil
}
func (store *SettingsStore) Path() string { return filepath.Join(store.directory, settingsName) }
func (store *SettingsStore) Read() (map[string]string, bool, error) {
	root, err := store.open(false)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	before, err := root.Lstat(settingsName)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, false, nil
	}
	if err != nil || validateSettingsFile(before) != nil {
		return nil, false, settingsFailure("unsafe")
	}
	file, err := root.Open(settingsName)
	if err != nil {
		return nil, false, settingsFailure("unavailable")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(before, opened) || validateSettingsFile(opened) != nil {
		return nil, false, settingsFailure("unsafe")
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxSettingsBytes+1))
	if err != nil || len(raw) > maxSettingsBytes {
		return nil, false, settingsFailure("invalid")
	}
	values, err := decodeSettings(raw)
	if err != nil {
		return nil, true, err
	}
	return values, true, nil
}
func (store *SettingsStore) Init() (bool, error) {
	_, exists, err := store.Read()
	if err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	if err := store.write(map[string]string{}, true); err != nil {
		return false, err
	}
	return true, nil
}
func (store *SettingsStore) Set(key, value string) error {
	if _, known := settingSpec(key); !known {
		return settingsFailure("invalid")
	}
	if value != "" {
		normalized, err := ValidateSetting(key, value)
		if err != nil {
			return err
		}
		value = normalized
	}
	values, exists, err := store.Read()
	if err != nil {
		return err
	}
	if value == "" {
		delete(values, key)
	} else {
		values[key] = value
	}
	return store.write(values, !exists)
}
func (store *SettingsStore) open(create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(store.directory, 0700); err != nil {
			return nil, settingsFailure("unavailable")
		}
	}
	before, err := os.Lstat(store.directory)
	if err != nil {
		return nil, err
	}
	if validateSettingsDirectory(before) != nil {
		return nil, settingsFailure("unsafe")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(store.directory))
	if err != nil {
		return nil, settingsFailure("unsafe")
	}
	resolved := filepath.Join(parent, filepath.Base(store.directory))
	root, err := os.OpenRoot(resolved)
	if err != nil {
		return nil, settingsFailure("unavailable")
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(before, opened) || validateSettingsDirectory(opened) != nil {
		root.Close()
		return nil, settingsFailure("unsafe")
	}
	return root, nil
}
func (store *SettingsStore) write(values map[string]string, create bool) error {
	root, err := store.open(true)
	if err != nil {
		return err
	}
	defer root.Close()
	encoded := map[string]any{}
	for key, value := range values {
		spec, _ := settingSpec(key)
		switch spec.Kind {
		case "bool":
			encoded[key] = value == "true"
		case "integer":
			number, _ := strconv.Atoi(value)
			encoded[key] = number
		default:
			encoded[key] = value
		}
	}
	document := struct {
		Version  int            `json:"schema_version"`
		Defaults map[string]any `json:"defaults"`
	}{1, encoded}
	var token [16]byte
	if _, err = rand.Read(token[:]); err != nil {
		return settingsFailure("unavailable")
	}
	name := ".settings-" + hex.EncodeToString(token[:])
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return settingsFailure("unavailable")
	}
	defer root.Remove(name)
	if err = file.Chmod(0600); err == nil {
		err = json.NewEncoder(file).Encode(document)
	}
	if err == nil {
		err = file.Sync()
	}
	original, statErr := file.Stat()
	closeErr := file.Close()
	if err != nil || statErr != nil || closeErr != nil {
		return settingsFailure("unavailable")
	}
	staged, err := root.Lstat(name)
	if err != nil || !os.SameFile(original, staged) || validateSettingsFile(staged) != nil {
		return settingsFailure("unsafe")
	}
	if create {
		err = root.Link(name, settingsName)
	} else {
		current, inspectErr := root.Lstat(settingsName)
		if inspectErr != nil || validateSettingsFile(current) != nil {
			return settingsFailure("unsafe")
		}
		err = root.Rename(name, settingsName)
	}
	if err != nil {
		return settingsFailure("unavailable")
	}
	return syncSettingsDirectory(root)
}

func decodeSettings(raw []byte) (map[string]string, error) {
	if !utf8.Valid(raw) {
		return nil, settingsFailure("invalid")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	value, err := settingsValue(decoder, 0)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, settingsFailure("invalid")
	}
	object, ok := value.(map[string]any)
	if !ok || len(object) != 2 || object["schema_version"] != json.Number("1") {
		return nil, settingsFailure("invalid")
	}
	defaults, ok := object["defaults"].(map[string]any)
	if !ok {
		return nil, settingsFailure("invalid")
	}
	result := map[string]string{}
	for key, value := range defaults {
		spec, known := settingSpec(key)
		if !known {
			return nil, settingsFailure("invalid")
		}
		var text string
		switch item := value.(type) {
		case string:
			text = item
		case bool:
			if spec.Kind != "bool" {
				return nil, settingsFailure("invalid")
			}
			text = strconv.FormatBool(item)
		case json.Number:
			if spec.Kind != "integer" {
				return nil, settingsFailure("invalid")
			}
			text = string(item)
		default:
			return nil, settingsFailure("invalid")
		}
		normalized, err := ValidateSetting(key, text)
		if err != nil {
			return nil, err
		}
		result[key] = normalized
	}
	return result, nil
}
func settingsValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > 3 {
		return nil, settingsFailure("invalid")
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, settingsFailure("invalid")
	}
	delimiter, compound := token.(json.Delim)
	if !compound {
		return token, nil
	}
	if delimiter != '{' {
		return nil, settingsFailure("invalid")
	}
	result := map[string]any{}
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return nil, settingsFailure("invalid")
		}
		if _, exists := result[key]; exists {
			return nil, settingsFailure("invalid")
		}
		value, err := settingsValue(decoder, depth+1)
		if err != nil {
			return nil, err
		}
		result[key] = value
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return nil, settingsFailure("invalid")
	}
	return result, nil
}
