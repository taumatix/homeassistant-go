package entity

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// This file reads discovery options as Home Assistant's schemas coerce them:
// an integration may write a number where a string belongs, and the reverse.
// Each function follows the validator it names and reports false for what that
// validator refuses.

// asText is cv.string: Python's str() of a scalar. null, lists and objects are
// no string.
func asText(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case bool:
		if v {
			return "True", true
		}
		return "False", true
	case json.Number:
		return pythonNumber(v), true
	case float64:
		// How it was written is not known any more.
		return FormatNumber(v), true
	case int, int64, uint64:
		return fmt.Sprint(v), true
	}
	return "", false
}

// pythonNumber spells a JSON number as str() spells what Python read it as: an
// integer as written, and a float with a fraction or an exponent.
func pythonNumber(number json.Number) string {
	written := number.String()
	if !strings.ContainsAny(written, ".eE") {
		return written
	}
	value, err := strconv.ParseFloat(written, 64)
	if err != nil {
		return written
	}
	if size := math.Abs(value); value != 0 && (size < 1e-4 || size >= 1e16) {
		return strconv.FormatFloat(value, 'e', -1, 64)
	}
	text := FormatNumber(value)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}

// asNumber is Coerce(float), but for what JSON cannot hold: NaN and infinity.
func asNumber(value any) (float64, bool) {
	if v, ok := value.(bool); ok {
		if v {
			return 1, true
		}
		return 0, true
	}
	text, ok := asText(value)
	if !ok {
		return 0, false
	}
	number, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	return number, err == nil && finite(number)
}

func finite(number float64) bool { return !math.IsNaN(number) && !math.IsInf(number, 0) }

// asInteger is Coerce(int): a number loses its fraction, text must be a whole
// number.
func asInteger(value any) (int, bool) {
	if text, ok := value.(string); ok {
		number, err := strconv.Atoi(strings.TrimSpace(text))
		return number, err == nil
	}
	number, ok := asNumber(value)
	if !ok || math.Abs(number) > math.MaxInt32 {
		return 0, false
	}
	return int(number), true
}

// asBool is cv.boolean.
func asBool(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on", "enable":
			return true, true
		case "0", "false", "no", "off", "disable":
			return false, true
		}
		return false, false
	}
	number, ok := asNumber(value)
	return number != 0, ok
}

// asTextList is cv.ensure_list of cv.string: one string is a list of one.
func asTextList(value any) ([]string, bool) {
	items, ok := value.([]any)
	if !ok {
		if texts, ok := value.([]string); ok {
			return texts, true
		}
		items = []any{value}
	}
	texts := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := asText(item)
		if !ok {
			return nil, false
		}
		texts = append(texts, text)
	}
	return texts, true
}

// asIntegerList is cv.ensure_list of cv.positive_int and friends: one number is
// a list of one.
func asIntegerList(value any) ([]int, bool) {
	items, ok := value.([]any)
	if !ok {
		if numbers, ok := value.([]int); ok {
			return numbers, true
		}
		items = []any{value}
	}
	numbers := make([]int, 0, len(items))
	for _, item := range items {
		number, ok := asInteger(item)
		if !ok {
			return nil, false
		}
		numbers = append(numbers, number)
	}
	return numbers, true
}

// Value is what the seed copies from config into its attribute, coerced to
// Type. It reports false when the option is unset or cannot be coerced.
func (s Seed) Value(config Config) (any, bool) {
	value := config[s.ConfigKey]
	if value == nil {
		return nil, false
	}
	switch s.Type {
	case SeedText:
		return asText(value)
	case SeedNumber:
		return asNumber(value)
	case SeedInteger:
		return asInteger(value)
	case SeedBool:
		return asBool(value)
	case SeedTextList:
		return asTextList(value)
	case SeedIntegerList:
		return asIntegerList(value)
	}
	return value, true
}
