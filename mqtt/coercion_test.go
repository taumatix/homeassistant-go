package mqtt_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/domains/switches"
)

// Home Assistant coerces discovery options to the type its schema gives them
// (cv.string is Python's str), so integrations get away with publishing
// numbers for strings and the reverse.

func TestACommandPayloadWrittenAsANumberIsSentAsOne(t *testing.T) {
	for written, sent := range map[string]string{`1`: "1", `1.0`: "1.0", `2.50`: "2.5", `1e3`: "1000.0", `true`: "True", `"go"`: "go"} {
		t.Run(written, func(t *testing.T) {
			broker, client := discovered(t, "switch", "relay", `{"command_topic": "set", "payload_on": `+written+`}`)

			require.NoError(t, switches.Get(client, "relay").TurnOn(t.Context()))

			broker.AwaitPayload(t, "set", sent)
		})
	}
}

func TestANumericStatePayloadIsRecognised(t *testing.T) {
	broker, client := discovered(t, "switch", "relay", `{"state_topic": "state", "payload_on": 1, "payload_off": 0}`)
	publish := watch(t, broker, switches.Get(client, "relay").Handle)

	assert.Equal(t, "on", publish("state", "1").new.State)
	assert.Equal(t, "off", publish("state", "0").new.State)
}

func TestACommandPayloadWhichIsNoStringIsNotReplacedByTheDefault(t *testing.T) {
	broker, client := discovered(t, "switch", "relay", `{"command_topic": "set", "payload_on": ["1"]}`)

	err := switches.Get(client, "relay").TurnOn(t.Context())

	assert.ErrorContains(t, err, "payload_on")
	_, published := broker.Published("set")
	assert.False(t, published)
}

func TestAMistypedSeedIsCoercedAsCoreWould(t *testing.T) {
	broker, client := discovered(t, "climate", "hvac", `{
		"current_temperature_topic": "current",
		"min_temp": "7", "max_temp": " 30.5 ", "temp_step": 1,
		"modes": ["off", "heat"], "fan_modes": [1, 2], "preset_modes": "eco"}`)
	handle := climate.Get(client, "hvac")
	publish := watch(t, broker, handle.Handle)

	changed := publish("current", "20")

	assert.Equal(t, 7.0, changed.new.Attributes.MinTemp)
	assert.Equal(t, 30.5, changed.new.Attributes.MaxTemp)
	assert.Equal(t, ha.P(20.0), changed.new.Attributes.CurrentTemperature)
	assert.Equal(t, &[]string{"1", "2"}, changed.new.Attributes.FanModes)
	assert.Equal(t, &[]string{"eco"}, changed.new.Attributes.PresetModes)
	_, err := handle.State(t.Context())
	require.NoError(t, err)
}

// A seed core would refuse is left out: the rest of the state stays readable.
func TestASeedWhichCannotBeCoercedIsSkipped(t *testing.T) {
	broker, client := discovered(t, "climate", "hvac",
		`{"current_temperature_topic": "current", "min_temp": "cold", "max_temp": 30, "modes": [["off"]]}`)
	publish := watch(t, broker, climate.Get(client, "hvac").Handle)

	changed := publish("current", "20")

	assert.Zero(t, changed.new.Attributes.MinTemp)
	assert.Empty(t, changed.new.Attributes.HVACModes)
	assert.Equal(t, 30.0, changed.new.Attributes.MaxTemp)
}

// JSON has no NaN or infinity, so such a number must not enter the state.
func TestAStateWhichIsNoFiniteNumberLeavesTheStateReadable(t *testing.T) {
	for _, payload := range []string{"nan", "inf", "-Infinity"} {
		t.Run(payload, func(t *testing.T) {
			broker, client := discovered(t, "climate", "hvac", `{"current_temperature_topic": "current"}`)
			publish := watch(t, broker, climate.Get(client, "hvac").Handle)

			assert.Nil(t, publish("current", payload).new.Attributes.CurrentTemperature)
		})
	}
}
