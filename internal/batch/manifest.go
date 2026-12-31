// Package batch validates structured manifests and stores private execution checkpoints.
package batch

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type Item struct {
	ID            string      `json:"id"`
	Kind          string      `json:"kind"`
	Model         string      `json:"model"`
	PromptFile    string      `json:"prompt_file,omitempty"`
	Output        string      `json:"output,omitempty"`
	BudgetUSD     string      `json:"budget_usd,omitempty"`
	Resolution    string      `json:"resolution,omitempty"`
	Voice         string      `json:"voice,omitempty"`
	Format        string      `json:"format,omitempty"`
	MaxTokens     int         `json:"max_tokens,omitempty"`
	InputTokens   json.Number `json:"input_tokens,omitempty"`
	Seconds       int         `json:"seconds,omitempty"`
	RequireZDR    bool        `json:"require_zdr,omitempty"`
	RequireTEE    bool        `json:"require_tee,omitempty"`
	RequireZDRSet bool        `json:"-"`
	RequireTEESet bool        `json:"-"`
	MaxTokensSet  bool        `json:"-"`
}

type Manifest struct {
	Path, Digest, Key string
	Items             []Item
}

var itemPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)
var decimalPattern = regexp.MustCompile(`^[+]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE]([+-]?[0-9]+))?$`)

func ReadManifest(path string) (Manifest, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("The manifest path is invalid.")
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return Manifest{}, fmt.Errorf("The manifest file is unavailable.")
	}
	file, err := os.Open(absolute)
	if err != nil {
		return Manifest{}, fmt.Errorf("The manifest file could not be read.")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8*1024*1024 {
		return Manifest{}, fmt.Errorf("The manifest must be a regular file of at most 8 MiB.")
	}
	scanner := bufio.NewScanner(io.LimitReader(file, 8*1024*1024+1))
	scanner.Buffer(make([]byte, 4096), 64*1024)
	items := []Item{}
	ids := map[string]bool{}
	outputs := map[string]bool{}
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if len(items) >= 1000 {
			return Manifest{}, fmt.Errorf("A batch may contain at most 1000 items.")
		}
		item, err := decodeItem(line)
		if err != nil {
			return Manifest{}, fmt.Errorf("Manifest item %d: %s", len(items)+1, err.Error())
		}
		if err := normalizeItem(&item, filepath.Dir(absolute)); err != nil {
			return Manifest{}, fmt.Errorf("Manifest item %d: %s", len(items)+1, err.Error())
		}
		if ids[strings.ToLower(item.ID)] {
			return Manifest{}, fmt.Errorf("Manifest item IDs must be unique.")
		}
		ids[strings.ToLower(item.ID)] = true
		if item.Output != "" {
			if outputs[strings.ToLower(item.Output)] {
				return Manifest{}, fmt.Errorf("Manifest output paths must be unique.")
			}
			outputs[strings.ToLower(item.Output)] = true
		}
		items = append(items, item)
	}
	if scanner.Err() != nil {
		return Manifest{}, fmt.Errorf("The manifest contains an oversized or unreadable line.")
	}
	if len(items) == 0 {
		return Manifest{}, fmt.Errorf("The manifest contains no items.")
	}
	presence := make([][3]bool, len(items))
	for index, item := range items {
		presence[index] = [3]bool{item.RequireZDRSet, item.RequireTEESet, item.MaxTokensSet}
	}
	canonical, _ := json.Marshal(struct {
		Items    []Item
		Presence [][3]bool
	}{items, presence})
	digest := sha256.Sum256(canonical)
	key := sha256.Sum256([]byte(strings.ToLower(absolute)))
	return Manifest{Path: absolute, Digest: hex.EncodeToString(digest[:]), Key: hex.EncodeToString(key[:16]), Items: items}, nil
}

func normalizeItem(item *Item, directory string) error {
	if !itemPattern.MatchString(item.ID) || !modelPattern.MatchString(item.Model) {
		return fmt.Errorf("a safe unique ID and exact model ID are required")
	}
	switch item.Kind {
	case "chat", "image", "speech", "video":
	default:
		return fmt.Errorf("kind must be chat, image, speech, or video")
	}
	if item.BudgetUSD != "" {
		if _, err := Money(item.BudgetUSD); err != nil {
			return err
		}
	}
	if item.PromptFile != "" {
		item.PromptFile = localPath(directory, item.PromptFile)
	}
	if item.Output != "" {
		item.Output = localPath(directory, item.Output)
	}
	switch item.Kind {
	case "chat":
		if item.MaxTokens == 0 {
			item.MaxTokens = 256
		}
		if item.MaxTokens < 1 || item.MaxTokens > 1000000 {
			return fmt.Errorf("max_tokens must be between 1 and 1000000")
		}
		if item.InputTokens != "" {
			number, ok := new(big.Int).SetString(string(item.InputTokens), 10)
			if !ok || number.Sign() <= 0 || len(number.String()) > 30 {
				return fmt.Errorf("input_tokens must be a bounded positive integer")
			}
			item.InputTokens = json.Number(number.String())
		}
	case "image":
		if item.Resolution == "" {
			item.Resolution = "1K"
		}
	case "video":
		if item.Resolution == "" {
			item.Resolution = "720p"
		}
		if item.Seconds == 0 {
			item.Seconds = 5
		}
		if item.Seconds < 1 || item.Seconds > 60 {
			return fmt.Errorf("seconds must be between 1 and 60")
		}
	}
	return nil
}
func localPath(directory, path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(directory, path)
	}
	path = filepath.Clean(path)
	if parent, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(parent, filepath.Base(path))
	}
	return path
}
func Money(raw string) (*big.Rat, error) {
	if len(raw) > 120 || !decimalPattern.MatchString(raw) {
		return nil, fmt.Errorf("budgets must be bounded nonnegative decimal USD strings")
	}
	if at := strings.IndexAny(raw, "eE"); at >= 0 {
		exponent, err := strconv.Atoi(raw[at+1:])
		if err != nil || exponent < -60 || exponent > 30 {
			return nil, fmt.Errorf("budget exponent is outside the supported range")
		}
	}
	value, ok := new(big.Rat).SetString(raw)
	if !ok || value.Sign() < 0 || value.Num().BitLen() > 512 || value.Denom().BitLen() > 512 {
		return nil, fmt.Errorf("budget is outside the supported range")
	}
	return value, nil
}
func InputDigest(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:])
}

func decodeItem(line []byte) (Item, error) {
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.UseNumber()
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return Item{}, fmt.Errorf("each line must be one JSON object")
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return Item{}, fmt.Errorf("invalid JSON field")
		}
		if _, duplicate := fields[name]; duplicate {
			return Item{}, fmt.Errorf("duplicate manifest fields are not allowed")
		}
		switch name {
		case "id", "kind", "model", "prompt_file", "output", "budget_usd", "resolution", "voice", "format", "max_tokens", "input_tokens", "seconds", "require_zdr", "require_tee":
		default:
			return Item{}, fmt.Errorf("only exact documented field names are accepted; inline input, keys, URLs, and commands are forbidden")
		}
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return Item{}, fmt.Errorf("manifest fields must have explicit non-null values")
		}
		fields[name] = raw
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return Item{}, fmt.Errorf("invalid manifest object")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return Item{}, fmt.Errorf("each line must contain exactly one JSON object")
	}
	canonical, err := json.Marshal(fields)
	if err != nil {
		return Item{}, fmt.Errorf("invalid manifest values")
	}
	var item Item
	if json.Unmarshal(canonical, &item) != nil {
		return Item{}, fmt.Errorf("manifest values must use the documented string, integer, or boolean types")
	}
	applicable := map[string]bool{"id": true, "kind": true, "model": true, "prompt_file": true, "output": true, "budget_usd": true}
	switch item.Kind {
	case "chat":
		for _, name := range []string{"max_tokens", "input_tokens", "require_zdr", "require_tee"} {
			applicable[name] = true
		}
	case "image":
		applicable["resolution"] = true
	case "speech":
		applicable["voice"] = true
		applicable["format"] = true
	case "video":
		applicable["resolution"] = true
		applicable["seconds"] = true
	default:
		return Item{}, fmt.Errorf("kind must be chat, image, speech, or video")
	}
	for name, raw := range fields {
		if !applicable[name] {
			return Item{}, fmt.Errorf("a parameter is not applicable to this item kind")
		}
		if len(raw) > 0 && raw[0] == '"' {
			var value string
			_ = json.Unmarshal(raw, &value)
			if strings.TrimSpace(value) == "" {
				return Item{}, fmt.Errorf("explicit string fields must not be empty")
			}
		}
	}
	if _, present := fields["seconds"]; present && item.Seconds < 1 {
		return Item{}, fmt.Errorf("explicit seconds must be positive")
	}
	if _, present := fields["max_tokens"]; present && item.MaxTokens < 1 {
		return Item{}, fmt.Errorf("explicit max_tokens must be positive")
	}
	_, item.RequireZDRSet = fields["require_zdr"]
	_, item.RequireTEESet = fields["require_tee"]
	_, item.MaxTokensSet = fields["max_tokens"]
	return item, nil
}
