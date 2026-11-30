//go:build integration

package ha_test

import (
	"context"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func waitClimate(t *testing.T, thermostat *climate.Entity, predicate func(*climate.State) bool, message string) *climate.State {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		state, err := thermostat.State(context.Background())
		if err == nil && predicate(state) {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s (last state %+v, last error %v)", message, state, err)
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// TestClimateEndToEnd drives one climate entity through all three roles: an
// MQTT device serves it, the HTTP client controls and watches it through
// services and WebSocket events, and the MQTT client controls and watches it
// through the discovery config topics.
func TestClimateEndToEnd(t *testing.T) {
	e := newMQTTTestEnv(t)
	objectID := e.prefix + "/hvac"

	// Device role: announce the entity and echo every command as state, like
	// a real appliance confirming what it was asked to do.
	device, err := climate.NewDevice(e.ctx, e.mqtt, objectID,
		climate.WithName(e.prefix+" hvac"),
		climate.WithHVACModes(climate.HVACModeOff, climate.HVACModeHeat),
		climate.WithFanModes(climate.FanModeLow, climate.FanModeHigh),
		climate.WithTemperatureLimits(5, 30),
		climate.WithDeviceDetails(*e.device()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { device.Delete(context.Background()) })
	device.OnHVACModeCommand(func(_ context.Context, mode climate.HVACMode) error { return device.ReportHVACMode(e.ctx, mode) })
	device.OnFanModeCommand(func(_ context.Context, mode climate.FanMode) error { return device.ReportFanMode(e.ctx, mode) })
	device.OnTemperatureCommand(func(_ context.Context, temperature float64) error {
		return device.ReportTargetTemperature(e.ctx, temperature)
	})

	require.NoError(t, device.ReportHVACMode(e.ctx, climate.HVACModeOff))
	require.NoError(t, device.ReportFanMode(e.ctx, climate.FanModeLow))
	require.NoError(t, device.ReportCurrentTemperature(e.ctx, 19.5))

	// HTTP controller role: the entity appears with its reported state.
	entityID := e.findEntity(t, "climate")
	thermostat := climate.Get(e.rest, entityID)
	t.Cleanup(func() { e.rest.Close() })
	waitClimate(t, thermostat, func(s *climate.State) bool {
		return s.State == "off" &&
			s.Attributes.FanMode != nil && *s.Attributes.FanMode == "low" &&
			s.Attributes.CurrentTemperature != nil && *s.Attributes.CurrentTemperature == 19.5
	}, "the reported device state should reach the HTTP controller")

	type change struct{ old, new *climate.State }
	httpChanges := make(chan change, 32)
	unsubscribe, err := thermostat.Subscribe(e.ctx, func(old, new *climate.State) {
		httpChanges <- change{old: old, new: new}
	})
	require.NoError(t, err)
	t.Cleanup(func() { unsubscribe(context.Background()) })

	// HTTP command -> device callback -> state echo -> HTTP state and event.
	require.NoError(t, thermostat.SetHVACMode(e.ctx, climate.HVACModeHeat))
	waitClimate(t, thermostat, func(s *climate.State) bool { return s.State == "heat" },
		"the HVAC mode command should round trip through the device")
	require.NoError(t, thermostat.SetFanMode(e.ctx, climate.FanModeHigh))
	require.NoError(t, thermostat.SetTemperature(e.ctx, 22.5))
	waitClimate(t, thermostat, func(s *climate.State) bool {
		return s.Attributes.FanMode != nil && *s.Attributes.FanMode == "high" &&
			s.Attributes.TargetTemperature != nil && *s.Attributes.TargetTemperature == 22.5
	}, "fan mode and target temperature commands should round trip through the device")

	// The WebSocket subscription observed the transition with old and new.
	require.Eventually(t, func() bool {
		for {
			select {
			case c := <-httpChanges:
				if c.new != nil && c.new.State == "heat" {
					assert.NotNil(t, c.old, "the entity existed before the change")
					return true
				}
			default:
				return false
			}
		}
	}, 20*time.Second, 250*time.Millisecond, "the WebSocket subscription should observe the mode change")

	// MQTT controller role: the discovery registry exposes the entity.
	climates, err := climate.List(e.ctx, e.mqtt)
	require.NoError(t, err)
	ids := []string{}
	for _, c := range climates {
		ids = append(ids, c.ID())
	}
	require.Contains(t, ids, objectID)

	mqttClimate := climate.Get(e.mqtt, objectID)
	waitClimate(t, mqttClimate, func(s *climate.State) bool {
		return s.State == "heat" &&
			s.Attributes.FanMode != nil && *s.Attributes.FanMode == "high" &&
			s.Attributes.TargetTemperature != nil && *s.Attributes.TargetTemperature == 22.5
	}, "the MQTT controller should read the retained device state")

	mqttChanges := make(chan change, 32)
	unsubscribeMQTT, err := mqttClimate.Subscribe(e.ctx, func(old, new *climate.State) {
		mqttChanges <- change{old: old, new: new}
	})
	require.NoError(t, err)
	t.Cleanup(func() { unsubscribeMQTT(context.Background()) })

	// MQTT command -> device callback -> state echo -> both controllers see it.
	require.NoError(t, mqttClimate.SetTemperature(e.ctx, 21))
	waitClimate(t, mqttClimate, func(s *climate.State) bool {
		return s.Attributes.TargetTemperature != nil && *s.Attributes.TargetTemperature == 21
	}, "the MQTT controller should see the temperature it commanded")
	waitClimate(t, thermostat, func(s *climate.State) bool {
		return s.Attributes.TargetTemperature != nil && *s.Attributes.TargetTemperature == 21
	}, "the HTTP controller should converge on the same temperature")

	require.Eventually(t, func() bool {
		for {
			select {
			case c := <-mqttChanges:
				if c.new != nil && c.new.Attributes.TargetTemperature != nil && *c.new.Attributes.TargetTemperature == 21 {
					if assert.NotNil(t, c.old, "a previous snapshot existed") {
						assert.NotNil(t, c.old.Attributes.TargetTemperature)
					}
					return true
				}
			default:
				return false
			}
		}
	}, 20*time.Second, 250*time.Millisecond, "the MQTT subscription should observe the temperature change")

	// Device shutdown: the entity goes unavailable for the HTTP controller.
	require.NoError(t, device.Close(e.ctx))
	waitClimate(t, thermostat, func(s *climate.State) bool { return s.State == "unavailable" },
		"the entity should become unavailable once the device closes")
}
