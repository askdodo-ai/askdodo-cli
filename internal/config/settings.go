package config

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SettingSpec is the entire non-sensitive preference surface. Credentials,
// consent, budgets, network locations and private-data paths are never settings.
type SettingSpec struct{ Key, Environment, Builtin, Kind string }

var settingSpecs = []SettingSpec{
	{"json", "ASKDODO_JSON", "false", "bool"},
	{"text_model", "ASKDODO_TEXT_MODEL", "", "model"}, {"video_model", "ASKDODO_VIDEO_MODEL", "", "model"}, {"image_model", "ASKDODO_IMAGE_MODEL", "", "model"}, {"audio_model", "ASKDODO_AUDIO_MODEL", "", "model"},
	{"video_resolution", "ASKDODO_VIDEO_RESOLUTION", "720p", "resolution"}, {"image_resolution", "ASKDODO_IMAGE_RESOLUTION", "1K", "resolution"},
	{"voice", "ASKDODO_VOICE", "", "voice"}, {"format", "ASKDODO_FORMAT", "", "format"},
	{"max_tokens", "ASKDODO_MAX_TOKENS", "256", "integer"},
	{"require_zdr", "ASKDODO_REQUIRE_ZDR", "false", "bool"}, {"require_tee", "ASKDODO_REQUIRE_TEE", "false", "bool"},
}
var settingModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)
var settingResolution = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_:x-]{0,31}$`)

type SettingValue struct{ Value, Source string }
type Defaults struct {
	Values      map[string]SettingValue
	Path        string
	FilePresent bool
}

func (defaults Defaults) Get(key string) (string, string, bool) {
	value, ok := defaults.Values[key]
	return value.Value, value.Source, ok
}
func SettingSpecs() []SettingSpec {
	result := append([]SettingSpec{}, settingSpecs...)
	sort.Slice(result, func(i, j int) bool { return result[i].Key < result[j].Key })
	return result
}
func settingSpec(key string) (SettingSpec, bool) {
	for _, spec := range settingSpecs {
		if spec.Key == key {
			return spec, true
		}
	}
	return SettingSpec{}, false
}

func SettingsDir() (string, error) {
	if value, ok := os.LookupEnv("ASKDODO_CONFIG_DIR"); ok && value != "" {
		if len(value) > 4096 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return "", settingsFailure("invalid")
		}
		return filepath.Abs(value)
	}
	directory, err := os.UserConfigDir()
	if err != nil {
		return "", settingsFailure("unavailable")
	}
	return filepath.Join(directory, "askdodo"), nil
}
func SettingsPath() (string, error) {
	directory, err := SettingsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, "settings.json"), nil
}

// LoadDefaults reads one private preferences document and only the explicitly
// named harmless environment variables above. It never examines a key file or
// ASKDODO_API_KEY, nor does it scan the process environment.
func LoadDefaults() (Defaults, error) {
	directory, err := SettingsDir()
	if err != nil {
		if selected, _ := os.LookupEnv("ASKDODO_CONFIG_DIR"); selected != "" {
			return Defaults{}, err
		}
		// Optional preferences must not break anonymous/help use when HOME is absent.
		return overlayDefaults(Defaults{Values: map[string]SettingValue{}}, os.LookupEnv)
	}
	return LoadDefaultsFrom(directory, os.LookupEnv)
}
func LoadDefaultsFrom(directory string, lookup func(string) (string, bool)) (Defaults, error) {
	store, err := NewSettingsStore(directory)
	if err != nil {
		return Defaults{}, err
	}
	values, present, err := store.Read()
	if err != nil {
		return Defaults{}, err
	}
	result := Defaults{Values: map[string]SettingValue{}, Path: store.Path(), FilePresent: present}
	for key, value := range values {
		result.Values[key] = SettingValue{Value: value, Source: "file"}
	}
	return overlayDefaults(result, lookup)
}
func overlayDefaults(result Defaults, lookup func(string) (string, bool)) (Defaults, error) {
	if lookup != nil {
		for _, spec := range settingSpecs {
			if value, found := lookup(spec.Environment); found && value != "" {
				normalized, err := ValidateSetting(spec.Key, value)
				if err != nil {
					return Defaults{}, settingsFailure("invalid")
				}
				result.Values[spec.Key] = SettingValue{Value: normalized, Source: "environment"}
			}
		}
	}
	return result, nil
}
func DefaultModel(kind string) (string, error) {
	switch kind {
	case "text", "video", "image", "audio":
	default:
		return "", settingsFailure("invalid")
	}
	defaults, err := LoadDefaults()
	if err != nil {
		return "", err
	}
	value, _, _ := defaults.Get(kind + "_model")
	return value, nil
}
func ValidateSetting(key, value string) (string, error) {
	spec, known := settingSpec(key)
	if !known {
		return "", settingsFailure("invalid")
	}
	switch spec.Kind {
	case "bool":
		if value == "true" || value == "false" {
			return value, nil
		}
	case "integer":
		number, err := strconv.Atoi(value)
		if err == nil && number >= 1 && number <= 1000000 && strconv.Itoa(number) == value {
			return value, nil
		}
	case "model":
		if settingModel.MatchString(value) {
			return value, nil
		}
	case "resolution":
		if settingResolution.MatchString(value) {
			return value, nil
		}
	case "format":
		if value == "wav" || value == "mp3" || value == "flac" {
			return value, nil
		}
	case "voice":
		if utf8.ValidString(value) && utf8.RuneCountInString(value) <= 256 && strings.TrimSpace(value) == value && value != "" && strings.IndexFunc(value, unicode.IsControl) < 0 {
			return value, nil
		}
	}
	return "", settingsFailure("invalid")
}

type SettingsError struct{ Kind string }

func (err *SettingsError) Error() string {
	switch err.Kind {
	case "invalid":
		return "Preferences contain an unsupported key, value, or document. Use config list or doctor to inspect the settings; secrets, execution, budgets and paths are not preferences."
	case "unsafe":
		return "Preferences require an owner-controlled directory and a private regular settings.json file without symbolic links (file mode 600 on Unix)."
	default:
		return "The preferences file could not be read or saved safely. Existing settings were retained."
	}
}
func settingsFailure(kind string) error { return &SettingsError{Kind: kind} }
func SettingsErrorKind(err error) string {
	var problem *SettingsError
	if errors.As(err, &problem) {
		return problem.Kind
	}
	return "unavailable"
}
