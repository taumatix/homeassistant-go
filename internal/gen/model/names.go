package model

import (
	"strings"
	"unicode"
)

// CamelCase turns a documented name into an exported Go identifier:
// "hvac_mode" -> "HVACMode", "ONOFF" -> "Onoff".
func CamelCase(s string) string { return camelCase(s) }

var acronyms = []string{"HVAC", "MQTT"}

func camelCase(s string) string {
	out := ""
	upper := true
	lastWasLower := false
	for _, r := range s {
		switch r {
		case '-', '_', ' ', '.', '/':
			upper = true
		default:
			switch {
			case upper:
				out += string(unicode.ToUpper(r))
			case lastWasLower && unicode.IsUpper(r):
				out += string(r)
			default:
				out += string(unicode.ToLower(r))
			}
			upper = false
			for _, acronym := range acronyms {
				if len(out) >= len(acronym) && strings.EqualFold(out[len(out)-len(acronym):], acronym) {
					out = out[:len(out)-len(acronym)] + acronym
					upper = true
				}
			}
		}
		lastWasLower = unicode.IsLower(r)
	}
	return out
}

// snakeCase converts CamelCase to snake_case, keeping acronym runs together:
// "HVACMode" -> "hvac_mode".
func snakeCase(name string) string {
	runes := []rune(name)
	words := []string{}
	start := 0
	for i := 1; i < len(runes); i++ {
		if unicode.IsUpper(runes[i]) && (unicode.IsLower(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
			words = append(words, string(runes[start:i]))
			start = i
		}
	}
	words = append(words, string(runes[start:]))
	return strings.ToLower(strings.Join(words, "_"))
}

// lowerFirstWord lowercases the leading word of a CamelCase name:
// "HVACMode" -> "hvacMode".
func lowerFirstWord(name string) string {
	runes := []rune(name)
	i := 0
	for i < len(runes) && unicode.IsUpper(runes[i]) {
		i++
	}
	if i == 0 {
		return name
	}
	// The last capital of a run starts the next word.
	if i < len(runes) && i > 1 {
		i--
	}
	return strings.ToLower(string(runes[:i])) + string(runes[i:])
}

// paramName names the parameter carrying a capability: mode-like ones read
// best as "mode".
func paramName(capability string) string {
	if strings.HasSuffix(capability, "Mode") {
		return "mode"
	}
	return lowerFirstWord(capability)
}

// topicSuffix derives the default topic path of a config field:
// "ModeCommandTopic" -> "mode/set", "StateTopic" -> "state".
func topicSuffix(field, leaf string) string {
	prefix := field
	for _, suffix := range []string{"CommandTopic", "StateTopic", "Topic"} {
		if trimmed, ok := strings.CutSuffix(prefix, suffix); ok {
			prefix = trimmed
			break
		}
	}
	if prefix == "" {
		return leaf
	}
	return snakeCase(prefix) + "/" + leaf
}

// listOf joins names for prose: "a", "a and b", "a, b and c".
func listOf(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
