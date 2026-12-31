package speech

import (
	"crypto/sha256"
	"encoding/json"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)

// Estimate applies one row's step/minimum/rounding, then ceils the microUSD fee.
// It never uploads text or combines capabilities from multiple catalog rows.
func Estimate(rows []map[string]any, options Options, input string) (Plan, error) {
	if !modelPattern.MatchString(options.Model) || !utf8.ValidString(input) || strings.TrimSpace(input) == "" || len(input) > 1024*1024 {
		return Plan{}, invalid("invalid_text_or_model")
	}
	var selected map[string]any
	for _, row := range rows {
		if row["id"] != options.Model {
			continue
		}
		if selected != nil {
			return Plan{}, unknown("ambiguous_model")
		}
		selected = row
	}
	if selected == nil {
		return Plan{}, unknown("model_not_found")
	}
	if selected["capability"] != "tts" {
		return Plan{}, invalid("tts_only")
	}
	count := int64(utf8.RuneCountInString(input))
	maximum, ok := whole(selected["max_input_chars"])
	if !ok || maximum.Sign() <= 0 {
		return Plan{}, unknown("missing_character_limit")
	}
	if maximum.Cmp(big.NewInt(count)) < 0 {
		return Plan{}, invalid("text_too_long")
	}
	if englishOnly(selected["languages"]) && hasCJK(input) {
		return Plan{}, invalid("english_only")
	}
	voice, err := choice(options.Voice, selected, "default_voice", "voices")
	if err != nil {
		return Plan{}, err
	}
	format, err := choice(options.Format, selected, "default_response_format", "response_formats")
	if err != nil {
		return Plan{}, err
	}
	if format != "wav" && format != "mp3" && format != "flac" {
		return Plan{}, invalid("unverifiable_audio_format")
	}
	billed, fee, err := charge(selected, count)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{Model: options.Model, Voice: voice, Format: format, UnitUSD: decimal(fee, 6, 2), Credits: decimal(fee, 4, 0), CodePoints: count, BilledCharacters: billed, digest: sha256.Sum256([]byte(input)), verified: true}
	plan.approved = approvedPlan{options: Options{Model: plan.Model, Voice: plan.Voice, Format: plan.Format}, unitUSD: plan.UnitUSD, credits: plan.Credits, points: count, billed: billed}
	return plan, nil
}

func choice(value string, row map[string]any, defaultName, valuesName string) (string, error) {
	if value == "" {
		value, _ = row[defaultName].(string)
	}
	if value == "" || utf8.RuneCountInString(value) > 256 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", unknown("missing_parameter_default")
	}
	items, ok := row[valuesName].([]any)
	if !ok || len(items) == 0 {
		return "", unknown("missing_parameter_choices")
	}
	found := false
	for _, item := range items {
		text, ok := item.(string)
		if !ok || text == "" {
			return "", unknown("invalid_parameter_choices")
		}
		if text == value {
			found = true
		}
	}
	if !found {
		return "", invalid("unsupported_parameter")
	}
	return value, nil
}

func charge(row map[string]any, count int64) (int64, *big.Int, error) {
	pricing, ok := row["pricing"].(map[string]any)
	if !ok || pricing["billing"] != "per_1k_characters" || pricing["unit"] != "microUSD/1k_characters" {
		return 0, nil, unknown("unknown_pricing_basis")
	}
	rate, ok := whole(pricing["price_microusd"])
	if !ok {
		return 0, nil, unknown("invalid_price")
	}
	rule, ok := pricing["billing_rule"].(map[string]any)
	if !ok || rule["step_unit"] != "chars" {
		return 0, nil, unknown("missing_billing_rule")
	}
	step, stepOK := whole(rule["step"])
	minimum, minOK := whole(rule["min_steps"])
	if !stepOK || !minOK || step.Sign() == 0 {
		return 0, nil, unknown("invalid_billing_step")
	}
	steps, remainder := new(big.Int), new(big.Int)
	steps.QuoRem(big.NewInt(count), step, remainder)
	switch rule["rounding"] {
	case "ceil":
		if remainder.Sign() > 0 {
			steps.Add(steps, big.NewInt(1))
		}
	case "floor":
	default:
		return 0, nil, unknown("unknown_billing_rounding")
	}
	if steps.Cmp(minimum) < 0 {
		steps.Set(minimum)
	}
	billed := new(big.Int).Mul(steps, step)
	if !billed.IsInt64() {
		return 0, nil, unknown("billing_quantity_out_of_range")
	}
	fee, rest := new(big.Int), new(big.Int)
	fee.QuoRem(new(big.Int).Mul(billed, rate), big.NewInt(1000), rest)
	if rest.Sign() > 0 {
		fee.Add(fee, big.NewInt(1))
	}
	return billed.Int64(), fee, nil
}

func whole(value any) (*big.Int, bool) {
	var text string
	switch number := value.(type) {
	case string:
		text = number
	case json.Number:
		text = string(number)
	case int:
		text = strconv.Itoa(number)
	case int64:
		text = strconv.FormatInt(number, 10)
	default:
		return nil, false
	}
	if len(text) == 0 || len(text) > 120 {
		return nil, false
	}
	for _, char := range text {
		if char < '0' || char > '9' {
			return nil, false
		}
	}
	result, ok := new(big.Int).SetString(text, 10)
	return result, ok
}

func decimal(amount *big.Int, places, minimum int) string {
	text := amount.String()
	for len(text) <= places {
		text = "0" + text
	}
	text = text[:len(text)-places] + "." + text[len(text)-places:]
	for len(text)-strings.IndexByte(text, '.')-1 > minimum && strings.HasSuffix(text, "0") {
		text = strings.TrimSuffix(text, "0")
	}
	return strings.TrimSuffix(text, ".")
}

func englishOnly(value any) bool {
	languages, ok := value.([]any)
	return ok && len(languages) == 1 && languages[0] == "en"
}
func hasCJK(text string) bool {
	for _, char := range text {
		if unicode.In(char, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Bopomofo) {
			return true
		}
	}
	return false
}
