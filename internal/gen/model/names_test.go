package model_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/taumatix/homeassistant-go/internal/gen/model"
)

// Identifiers are public API, so the casing rules must not move.
func TestCamelCase(t *testing.T) {
	for documented, identifier := range map[string]string{
		"string list":                     "StringList",
		"string_list":                     "StringList",
		"string-list":                     "StringList",
		"string.list":                     "StringList",
		"StringListSlice":                 "StringListSlice",
		"ClimateHVAC Temperature Control": "ClimateHVACTemperatureControl",
		"CLIMATEHVACACTION":               "ClimateHVACAction",
		"hvac_mode":                       "HVACMode",
		"ONOFF":                           "Onoff",
	} {
		assert.Equal(t, identifier, model.CamelCase(documented), documented)
	}
}
