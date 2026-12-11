package mqtt_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/siren"
)

// A siren with its own off template expects Home Assistant to render it, so a
// raw payload_off would not be what the device listens for.
func TestSirenTurnOffRefusesAnOffTemplate(t *testing.T) {
	_, client := discovered(t, "siren", "alarm", `{"command_topic": "alarm/set", "command_off_template": "{\"state\": \"off\"}"}`)
	handle := siren.Get(client, "alarm")

	assert.ErrorContains(t, handle.TurnOff(t.Context()), "command template")
	require.NoError(t, handle.TurnOn(t.Context()), "the off template does not concern turn_on")
}
