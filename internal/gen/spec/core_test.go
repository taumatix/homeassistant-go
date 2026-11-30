package spec_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// ofEveryEntity are the attributes Home Assistant's base entity adds to any
// state, which are not the domain's.
var ofEveryEntity = []string{
	"assumed_state", "attribution", "entity_picture", "friendly_name", "icon", "restored",
	"device_class", "supported_features", "unit_of_measurement",
}

// ofOneIntegration are captured attributes an integration adds on its own
// (extra_state_attributes), or a release before 2026.11 published. No entity
// component declares them as a state attribute in 2026.11.3.
var ofOneIntegration = map[string][]string{
	// manual/alarm_control_panel.py
	"alarm_control_panel": {"previous_state", "next_state"},
	// the demo integration's entities
	"device_tracker": {"battery"},
	"sensor":         {"battery_level"},
	"vacuum":         {"cleaned_area"},
	// removed from core in favour of the kelvin attributes
	"light": {"color_temp", "min_mireds", "max_mireds"},
}

// capturedAttributes lists, per domain, the attribute names a real Home
// Assistant published (api/testdata/states.json).
func capturedAttributes(t *testing.T) map[string][]string {
	t.Helper()
	data, err := os.ReadFile("../../../api/testdata/states.json")
	require.NoError(t, err)
	var states []struct {
		EntityID   string         `json:"entity_id"`
		Attributes map[string]any `json:"attributes"`
	}
	require.NoError(t, json.Unmarshal(data, &states))
	captured := map[string][]string{}
	for _, state := range states {
		domain, _, _ := strings.Cut(state.EntityID, ".")
		for name := range state.Attributes {
			if !slices.Contains(captured[domain], name) {
				captured[domain] = append(captured[domain], name)
			}
		}
	}
	return captured
}

func loaded(t *testing.T) map[string]spec.Domain {
	t.Helper()
	s, err := spec.Load("../../../" + spec.CoreDir)
	require.NoError(t, err)
	domains := map[string]spec.Domain{}
	for _, d := range s.Domains {
		domains[d.Kind] = d
	}
	return domains
}

// The extractor reads code; this holds what it read to what a running Home
// Assistant publishes.
func TestEveryAttributeARealHomeAssistantPublishedWasExtracted(t *testing.T) {
	domains := loaded(t)
	checked := 0
	for kind, names := range capturedAttributes(t) {
		domain, ok := domains[kind]
		if !ok || domain.Entity == nil {
			continue
		}
		extracted := []string{}
		for _, a := range domain.Entity.Attributes {
			extracted = append(extracted, a.Name)
		}
		for _, name := range names {
			if !slices.Contains(ofEveryEntity, name) && !slices.Contains(ofOneIntegration[kind], name) {
				assert.Contains(t, extracted, name, "%s publishes %s", kind, name)
				checked++
			}
		}
	}
	assert.Greater(t, checked, 40, "the capture no longer covers enough to mean anything")
}

// Facts known from core, one for each rule the extractor derives them with.
func TestExtractedClimate(t *testing.T) {
	climate := loaded(t)["climate"]

	attributes := map[string]spec.Attribute{}
	for _, a := range climate.Entity.Attributes {
		attributes[a.Name] = a
	}
	assert.Equal(t, "native_target_temperature", attributes["temperature"].Property,
		"the property comes from what state_attributes reads")
	assert.Equal(t, "enum:HVACAction", attributes["hvac_action"].Type)
	assert.Equal(t, []string{"off", "on"}, attributes["swing_horizontal_mode"].Values)
	assert.Equal(t, "HVACMode", climate.Entity.State.Enum)
	assert.Equal(t, []string{"hvac_mode"}, climate.MQTT.Wiring.Subscriptions["mode_state_topic"])
	assert.Contains(t, climate.MQTT.Wiring.Commands["set_hvac_mode"], "mode_command_topic")
	assert.Equal(t, "target_temperature_step", climate.MQTT.Wiring.Seeds["temp_step"])
}

func TestLoadRefusesAKeyItWouldDrop(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(dir+"/api.json", []byte(`{"rest":[],"websocket":[],"graphql":[]}`), 0o600))

	_, err := spec.Load(dir)

	assert.ErrorContains(t, err, "graphql")
}
