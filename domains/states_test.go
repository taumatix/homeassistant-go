// Package domains_test holds the hand-written tests of the generated domain
// packages. The generator only deletes files it wrote.
package domains_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/airquality"
	"github.com/taumatix/homeassistant-go/domains/alarmcontrolpanel"
	"github.com/taumatix/homeassistant-go/domains/binarysensor"
	"github.com/taumatix/homeassistant-go/domains/button"
	"github.com/taumatix/homeassistant-go/domains/calendar"
	"github.com/taumatix/homeassistant-go/domains/camera"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/domains/conversation"
	"github.com/taumatix/homeassistant-go/domains/cover"
	"github.com/taumatix/homeassistant-go/domains/date"
	"github.com/taumatix/homeassistant-go/domains/datetime"
	"github.com/taumatix/homeassistant-go/domains/devicetracker"
	"github.com/taumatix/homeassistant-go/domains/event"
	"github.com/taumatix/homeassistant-go/domains/fan"
	"github.com/taumatix/homeassistant-go/domains/humidifier"
	"github.com/taumatix/homeassistant-go/domains/light"
	"github.com/taumatix/homeassistant-go/domains/lock"
	"github.com/taumatix/homeassistant-go/domains/mediaplayer"
	"github.com/taumatix/homeassistant-go/domains/notify"
	"github.com/taumatix/homeassistant-go/domains/number"
	"github.com/taumatix/homeassistant-go/domains/selects"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/domains/siren"
	"github.com/taumatix/homeassistant-go/domains/stt"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/domains/text"
	haTime "github.com/taumatix/homeassistant-go/domains/time"
	"github.com/taumatix/homeassistant-go/domains/update"
	"github.com/taumatix/homeassistant-go/domains/vacuum"
	"github.com/taumatix/homeassistant-go/domains/valve"
	"github.com/taumatix/homeassistant-go/domains/waterheater"
	"github.com/taumatix/homeassistant-go/domains/weather"
	"github.com/taumatix/homeassistant-go/entity"
)

// decodeAs types a snapshot as a domain's attributes.
func decodeAs[A any](snapshot *entity.Snapshot) (any, error) {
	state, err := entity.Decode[A](snapshot)
	if err != nil {
		return nil, err
	}
	return state.Attributes, nil
}

var decoders = map[string]func(*entity.Snapshot) (any, error){
	airquality.Domain:        decodeAs[airquality.Attributes],
	alarmcontrolpanel.Domain: decodeAs[alarmcontrolpanel.Attributes],
	binarysensor.Domain:      decodeAs[binarysensor.Attributes],
	button.Domain:            decodeAs[button.Attributes],
	calendar.Domain:          decodeAs[calendar.Attributes],
	camera.Domain:            decodeAs[camera.Attributes],
	climate.Domain:           decodeAs[climate.Attributes],
	conversation.Domain:      decodeAs[conversation.Attributes],
	cover.Domain:             decodeAs[cover.Attributes],
	date.Domain:              decodeAs[date.Attributes],
	datetime.Domain:          decodeAs[datetime.Attributes],
	devicetracker.Domain:     decodeAs[devicetracker.Attributes],
	event.Domain:             decodeAs[event.Attributes],
	fan.Domain:               decodeAs[fan.Attributes],
	humidifier.Domain:        decodeAs[humidifier.Attributes],
	light.Domain:             decodeAs[light.Attributes],
	lock.Domain:              decodeAs[lock.Attributes],
	mediaplayer.Domain:       decodeAs[mediaplayer.Attributes],
	notify.Domain:            decodeAs[notify.Attributes],
	number.Domain:            decodeAs[number.Attributes],
	selects.Domain:           decodeAs[selects.Attributes],
	sensor.Domain:            decodeAs[sensor.Attributes],
	siren.Domain:             decodeAs[siren.Attributes],
	stt.Domain:               decodeAs[stt.Attributes],
	switches.Domain:          decodeAs[switches.Attributes],
	text.Domain:              decodeAs[text.Attributes],
	haTime.Domain:            decodeAs[haTime.Attributes],
	update.Domain:            decodeAs[update.Attributes],
	vacuum.Domain:            decodeAs[vacuum.Attributes],
	valve.Domain:             decodeAs[valve.Attributes],
	waterheater.Domain:       decodeAs[waterheater.Attributes],
	weather.Domain:           decodeAs[weather.Attributes],
}

// notEntityTypes are the captured domains the developer documentation does not
// list as entity types.
var notEntityTypes = []string{"image_processing", "input_boolean", "input_number", "person", "sun", "zone"}

func capturedStates(t *testing.T) []entity.Snapshot {
	t.Helper()
	data, err := os.ReadFile("../api/testdata/states.json")
	require.NoError(t, err)
	var states []struct {
		EntityID   string         `json:"entity_id"`
		State      string         `json:"state"`
		Attributes map[string]any `json:"attributes"`
	}
	require.NoError(t, json.Unmarshal(data, &states))
	snapshots := []entity.Snapshot{}
	for _, s := range states {
		snapshots = append(snapshots, entity.Snapshot{EntityID: s.EntityID, State: s.State, Attributes: s.Attributes})
	}
	return snapshots
}

// Every state captured from a real Home Assistant must decode into its
// domain's typed attributes: a wrong type would make State fail for users.
func TestEveryCapturedStateDecodes(t *testing.T) {
	decoded := 0
	for _, snapshot := range capturedStates(t) {
		domain, _, _ := strings.Cut(snapshot.EntityID, ".")
		decode, ok := decoders[domain]
		if !ok {
			assert.True(t, slices.Contains(notEntityTypes, domain), "captured domain %s has no decoder here", domain)
			continue
		}
		_, err := decode(&snapshot)
		assert.NoError(t, err, snapshot.EntityID)
		decoded++
	}
	assert.Greater(t, decoded, 50)
}

// attributesOf returns the first captured state of entity id that carries the
// attribute, typed.
func attributesOf[A any](t *testing.T, domain, attribute string) A {
	t.Helper()
	for _, snapshot := range capturedStates(t) {
		if strings.HasPrefix(snapshot.EntityID, domain+".") && snapshot.Attributes[attribute] != nil {
			state, err := entity.Decode[A](&snapshot)
			require.NoError(t, err)
			return state.Attributes
		}
	}
	require.Failf(t, "not captured", "no %s state has %s", domain, attribute)
	var none A
	return none
}

// Attributes whose wire names differ from the documented property names reach
// their typed fields.
func TestWireNamesReachTheTypedFields(t *testing.T) {
	assert.NotNil(t, attributesOf[climate.Attributes](t, "climate", "temperature").TargetTemperature)
	assert.NotNil(t, attributesOf[climate.Attributes](t, "climate", "target_temp_high").TargetTemperatureHigh)
	assert.NotNil(t, attributesOf[climate.Attributes](t, "climate", "humidity").TargetHumidity)
	assert.NotZero(t, attributesOf[waterheater.Attributes](t, "water_heater", "temperature").TargetTemperature)
	assert.NotZero(t, attributesOf[waterheater.Attributes](t, "water_heater", "operation_mode").CurrentOperation)
	assert.NotNil(t, attributesOf[cover.Attributes](t, "cover", "current_position").CurrentCoverPosition)
	assert.NotNil(t, attributesOf[cover.Attributes](t, "cover", "current_tilt_position").CurrentCoverTiltPosition)
	assert.NotNil(t, attributesOf[valve.Attributes](t, "valve", "current_position").CurrentValvePosition)
	assert.NotNil(t, attributesOf[fan.Attributes](t, "fan", "direction").CurrentDirection)
	assert.NotNil(t, attributesOf[humidifier.Attributes](t, "humidifier", "humidity").TargetHumidity)
	assert.NotZero(t, attributesOf[number.Attributes](t, "number", "max").MaxValue)
	assert.NotZero(t, attributesOf[weather.Attributes](t, "weather", "temperature").Temperature)
	assert.NotZero(t, attributesOf[calendar.Attributes](t, "calendar", "message").Message)
}
