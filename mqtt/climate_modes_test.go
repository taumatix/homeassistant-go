package mqtt_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/climate"
)

// Core's climate constants are FAN_ON = "on" and SWING_OFF = "off"
// (homeassistant/components/climate/const.py, 2026.11.3). The generated values
// used to be "fan_on" and "swing_off", which Home Assistant neither sends nor
// understands.
func TestClimateModeConstantsAreTheValuesHomeAssistantUses(t *testing.T) {
	assert.EqualValues(t, "on", climate.FanModeOn)
	assert.EqualValues(t, "off", climate.FanModeOff)
	assert.EqualValues(t, "low", climate.FanModeLow)
	assert.EqualValues(t, "on", climate.SwingModeOn)
	assert.EqualValues(t, "off", climate.SwingModeOff)
	assert.EqualValues(t, "vertical", climate.SwingModeVertical)
	assert.EqualValues(t, "on", climate.SwingHorizontalModeOn)
	assert.EqualValues(t, "off", climate.SwingHorizontalModeOff)
}

func TestAClimateDeviceReadsHomeAssistantsFanModesAndKeepsCustomOnes(t *testing.T) {
	broker, client := served(t)
	device, err := climate.NewDevice(t.Context(), client, "hvac", climate.WithFanModes(climate.FanModeOn, "turbo"))
	require.NoError(t, err)
	modes := make(chan climate.FanMode, 2)
	device.OnFanModeCommand(func(_ context.Context, mode climate.FanMode) error {
		modes <- mode
		return nil
	})

	broker.Publish(t, *device.Config().FanModeCommandTopic, "on", false)
	assert.Equal(t, climate.FanModeOn, receive(t, modes))

	// The fan modes are an open set: an integration's own must not be lost.
	broker.Publish(t, *device.Config().FanModeCommandTopic, "turbo", false)
	assert.Equal(t, climate.FanMode("turbo"), receive(t, modes))
}
