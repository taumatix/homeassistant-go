package domains_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/alarmcontrolpanel"
	"github.com/taumatix/homeassistant-go/domains/camera"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/domains/cover"
	"github.com/taumatix/homeassistant-go/domains/fan"
	"github.com/taumatix/homeassistant-go/domains/humidifier"
	"github.com/taumatix/homeassistant-go/domains/lawnmower"
	"github.com/taumatix/homeassistant-go/domains/light"
	"github.com/taumatix/homeassistant-go/domains/lock"
	"github.com/taumatix/homeassistant-go/domains/siren"
	"github.com/taumatix/homeassistant-go/domains/update"
	"github.com/taumatix/homeassistant-go/domains/vacuum"
	"github.com/taumatix/homeassistant-go/domains/valve"
	"github.com/taumatix/homeassistant-go/domains/waterheater"
)

// The feature flags below equal Home Assistant core's own IntFlag values, so
// the integer in a REST/WebSocket state's supported_features attribute decodes
// directly with them. Every value is quoted from the upstream file named on
// its test (homeassistant/components/<domain>/const.py at core's tag 2026.11.3,
// checked 2026-11-30). Each domain's pins are the FeatureBits of internal/gen/curate/<domain>.go, as bit
// positions: constant == 1 << position.

// Source: climate/const.py ClimateEntityFeature.
func TestClimateFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, climate.FeatureTargetTemperature)
	assert.EqualValues(t, 2, climate.FeatureTargetTemperatureRange)
	assert.EqualValues(t, 4, climate.FeatureTargetHumidity)
	assert.EqualValues(t, 8, climate.FeatureFanMode)
	assert.EqualValues(t, 16, climate.FeaturePresetMode)
	assert.EqualValues(t, 32, climate.FeatureSwingMode)
	assert.EqualValues(t, 128, climate.FeatureTurnOff)
	assert.EqualValues(t, 256, climate.FeatureTurnOn)
	assert.EqualValues(t, 512, climate.FeatureSwingHorizontalMode)
}

// Source: fan/const.py FanEntityFeature.
func TestFanFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, fan.FeatureSetSpeed)
	assert.EqualValues(t, 2, fan.FeatureOscillate)
	assert.EqualValues(t, 4, fan.FeatureDirection)
	assert.EqualValues(t, 8, fan.FeaturePresetMode)
	assert.EqualValues(t, 16, fan.FeatureTurnOff)
	assert.EqualValues(t, 32, fan.FeatureTurnOn)
}

// Source: light/const.py LightEntityFeature.
func TestLightFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 4, light.FeatureEffect)
	assert.EqualValues(t, 8, light.FeatureFlash)
	assert.EqualValues(t, 32, light.FeatureTransition)
}

// Source: vacuum/const.py VacuumEntityFeature, whose bits are not contiguous.
func TestVacuumFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 4, vacuum.FeaturePause)
	assert.EqualValues(t, 8, vacuum.FeatureStop)
	assert.EqualValues(t, 16, vacuum.FeatureReturnHome)
	assert.EqualValues(t, 32, vacuum.FeatureFanSpeed)
	assert.EqualValues(t, 256, vacuum.FeatureSendCommand)
	assert.EqualValues(t, 512, vacuum.FeatureLocate)
	assert.EqualValues(t, 1024, vacuum.FeatureCleanSpot)
	assert.EqualValues(t, 2048, vacuum.FeatureMap)
	assert.EqualValues(t, 4096, vacuum.FeatureState)
	assert.EqualValues(t, 8192, vacuum.FeatureStart)
	assert.EqualValues(t, 16384, vacuum.FeatureCleanArea)
}

// Source: lock/const.py LockEntityFeature.
func TestLockFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, lock.FeatureOpen)
}

// Source: valve/const.py ValveEntityFeature.
func TestValveFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, valve.FeatureOpen)
	assert.EqualValues(t, 2, valve.FeatureClose)
	assert.EqualValues(t, 4, valve.FeatureSetPosition)
	assert.EqualValues(t, 8, valve.FeatureStop)
}

// Source: alarm_control_panel/const.py AlarmControlPanelEntityFeature.
func TestAlarmControlPanelFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, alarmcontrolpanel.FeatureArmHome)
	assert.EqualValues(t, 2, alarmcontrolpanel.FeatureArmAway)
	assert.EqualValues(t, 4, alarmcontrolpanel.FeatureArmNight)
	assert.EqualValues(t, 8, alarmcontrolpanel.FeatureTrigger)
	assert.EqualValues(t, 16, alarmcontrolpanel.FeatureArmCustomBypass)
	assert.EqualValues(t, 32, alarmcontrolpanel.FeatureArmVacation)
}

// Source: siren/const.py SirenEntityFeature.
func TestSirenFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, siren.FeatureTurnOn)
	assert.EqualValues(t, 2, siren.FeatureTurnOff)
	assert.EqualValues(t, 4, siren.FeatureTones)
	assert.EqualValues(t, 8, siren.FeatureVolumeSet)
	assert.EqualValues(t, 16, siren.FeatureDuration)
}

// Source: humidifier/const.py HumidifierEntityFeature.
func TestHumidifierFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, humidifier.FeatureModes)
}

// Source: water_heater/const.py WaterHeaterEntityFeature.
func TestWaterHeaterFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, waterheater.FeatureTargetTemperature)
	assert.EqualValues(t, 2, waterheater.FeatureOperationMode)
	assert.EqualValues(t, 4, waterheater.FeatureAwayMode)
	assert.EqualValues(t, 8, waterheater.FeatureOnOff)
}

// Source: update/const.py UpdateEntityFeature.
func TestUpdateFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, update.FeatureInstall)
	assert.EqualValues(t, 2, update.FeatureSpecificVersion)
	assert.EqualValues(t, 4, update.FeatureProgress)
	assert.EqualValues(t, 8, update.FeatureBackup)
	assert.EqualValues(t, 16, update.FeatureReleaseNotes)
}

// Source: lawn_mower/const.py LawnMowerEntityFeature.
func TestLawnMowerFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, lawnmower.FeatureStartMowing)
	assert.EqualValues(t, 2, lawnmower.FeaturePause)
	assert.EqualValues(t, 4, lawnmower.FeatureDock)
	assert.EqualValues(t, 8, lawnmower.FeatureStop)
}

// Source: camera/const.py CameraEntityFeature.
func TestCameraFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, camera.FeatureOnOff)
	assert.EqualValues(t, 2, camera.FeatureStream)
}

// Source: cover/const.py CoverEntityFeature.
func TestCoverFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, cover.FeatureOpen)
	assert.EqualValues(t, 2, cover.FeatureClose)
	assert.EqualValues(t, 4, cover.FeatureSetPosition)
	assert.EqualValues(t, 8, cover.FeatureStop)
	assert.EqualValues(t, 16, cover.FeatureOpenTilt)
	assert.EqualValues(t, 32, cover.FeatureCloseTilt)
	assert.EqualValues(t, 64, cover.FeatureStopTilt)
	assert.EqualValues(t, 128, cover.FeatureSetTiltPosition)
	assert.EqualValues(t, 256, cover.FeatureSpeed)
}

// A REST state carries Home Assistant's own supported_features integer; these
// decode realistic ones (values as core reports them) with the library's flags.
func decodeSupportedFeatures[T any](t *testing.T, stateJSON string) T {
	t.Helper()
	var state struct {
		Attributes struct {
			SupportedFeatures T `json:"supported_features"`
		} `json:"attributes"`
	}
	require.NoError(t, json.Unmarshal([]byte(stateJSON), &state))
	return state.Attributes.SupportedFeatures
}

func TestLightSupportedFeaturesDecodeFromRESTState(t *testing.T) {
	// 44 = EFFECT(4) | FLASH(8) | TRANSITION(32), as a typical RGB bulb reports.
	f := decodeSupportedFeatures[light.Feature](t, `{"entity_id":"light.desk","state":"on","attributes":{"supported_features":44}}`)
	assert.NotZero(t, f&light.FeatureEffect)
	assert.NotZero(t, f&light.FeatureFlash)
	assert.NotZero(t, f&light.FeatureTransition)
	f = decodeSupportedFeatures[light.Feature](t, `{"attributes":{"supported_features":32}}`)
	assert.Zero(t, f&light.FeatureEffect)
	assert.NotZero(t, f&light.FeatureTransition)
}

func TestClimateSupportedFeaturesDecodeFromRESTState(t *testing.T) {
	// 411 = TARGET_TEMPERATURE(1) | TARGET_TEMPERATURE_RANGE(2) | FAN_MODE(8) |
	// PRESET_MODE(16) | TURN_OFF(128) | TURN_ON(256).
	f := decodeSupportedFeatures[climate.Feature](t, `{"entity_id":"climate.lounge","state":"heat","attributes":{"supported_features":411}}`)
	assert.NotZero(t, f&climate.FeatureTargetTemperature)
	assert.NotZero(t, f&climate.FeatureTargetTemperatureRange)
	assert.NotZero(t, f&climate.FeatureFanMode)
	assert.NotZero(t, f&climate.FeaturePresetMode)
	assert.NotZero(t, f&climate.FeatureTurnOff)
	assert.NotZero(t, f&climate.FeatureTurnOn)
	assert.Zero(t, f&climate.FeatureSwingMode)
	assert.Zero(t, f&climate.FeatureSwingHorizontalMode)
}

func TestFanSupportedFeaturesDecodeFromRESTState(t *testing.T) {
	// 57 = SET_SPEED(1) | PRESET_MODE(8) | TURN_OFF(16) | TURN_ON(32).
	f := decodeSupportedFeatures[fan.Feature](t, `{"entity_id":"fan.bedroom","state":"on","attributes":{"supported_features":57}}`)
	assert.NotZero(t, f&fan.FeatureSetSpeed)
	assert.NotZero(t, f&fan.FeaturePresetMode)
	assert.NotZero(t, f&fan.FeatureTurnOff)
	assert.NotZero(t, f&fan.FeatureTurnOn)
	assert.Zero(t, f&fan.FeatureOscillate)
	assert.Zero(t, f&fan.FeatureDirection)
}

func TestVacuumSupportedFeaturesDecodeFromRESTState(t *testing.T) {
	// 4156 = PAUSE(4) | STOP(8) | RETURN_HOME(16) | FAN_SPEED(32) | STATE(4096).
	f := decodeSupportedFeatures[vacuum.Feature](t, `{"entity_id":"vacuum.robo","state":"docked","attributes":{"supported_features":4156}}`)
	assert.NotZero(t, f&vacuum.FeaturePause)
	assert.NotZero(t, f&vacuum.FeatureStop)
	assert.NotZero(t, f&vacuum.FeatureReturnHome)
	assert.NotZero(t, f&vacuum.FeatureFanSpeed)
	assert.NotZero(t, f&vacuum.FeatureState)
	assert.Zero(t, f&vacuum.FeatureStart)
	assert.Zero(t, f&vacuum.FeatureLocate)
}
