package waterheater_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/waterheater"
)

// Home Assistant reports the away mode of a water heater as the attribute "away_mode", "on" or "off".
// Over REST and WebSocket it fills IsAwayModeOn. Over MQTT nothing does: the MQTT water heater has no
// away-mode topic in Home Assistant's discovery schema, so there is nothing to read it from.
func TestAwayModeAttributeIsDecoded(t *testing.T) {
	for _, state := range []string{"on", "off"} {
		var attributes waterheater.Attributes
		require.NoError(t, json.Unmarshal([]byte(`{"away_mode":"`+state+`","temperature":50}`), &attributes))
		require.NotNil(t, attributes.IsAwayModeOn)
		assert.Equal(t, state, *attributes.IsAwayModeOn)
	}

	var absent waterheater.Attributes
	require.NoError(t, json.Unmarshal([]byte(`{"temperature":50}`), &absent))
	assert.Nil(t, absent.IsAwayModeOn)
}
