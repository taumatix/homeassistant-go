package domains_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/taumatix/homeassistant-go/domains/humidifier"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/domains/waterheater"
)

// These constants carried the name of core's Python constant instead of its
// value: MODE_AUTO is "auto" (humidifier/const.py), STATE_ECO is "eco"
// (water_heater/const.py) and SensorDeviceClass.CO is "carbon_monoxide"
// (sensor/const.py), all in 2026.11.3. Climate's are tested with its device.
func TestConstantsAreTheValuesHomeAssistantUses(t *testing.T) {
	assert.EqualValues(t, "auto", humidifier.ModeAuto)
	assert.EqualValues(t, "eco", waterheater.OperationModeEco)
	assert.EqualValues(t, "heat_pump", waterheater.OperationModeHeatPump)
	assert.EqualValues(t, "carbon_monoxide", sensor.DeviceClassCo)
	assert.EqualValues(t, "carbon_dioxide", sensor.DeviceClassCo2)
}
