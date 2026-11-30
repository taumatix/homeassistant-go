//go:build integration

package ha_test

import (
	"context"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
)

// waitEntity polls a typed State method until the predicate holds.
func waitEntity[S any](t *testing.T, state func(context.Context) (*S, error), predicate func(*S) bool, message string) *S {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		snapshot, err := state(context.Background())
		if err == nil && predicate(snapshot) {
			return snapshot
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s (last state %+v, last error %v)", message, snapshot, err)
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// TestSensorEndToEnd drives the readonly class through all three roles: the
// device reports values, both controllers observe them.
func TestSensorEndToEnd(t *testing.T) {
	e := newMQTTTestEnv(t)
	objectID := e.prefix + "/temp"

	device, err := sensor.NewDevice(e.ctx, e.mqtt, objectID,
		sensor.WithName(e.prefix+" temp"),
		sensor.WithDeviceDetails(*e.device()),
		sensor.WithConfig(func(config *sensor.Config) {
			config.UnitOfMeasurement = ha.P("°C")
			config.DeviceClass = sensor.DeviceClassTemperature
		}),
	)
	require.NoError(t, err)
	t.Cleanup(func() { device.Delete(context.Background()) })
	require.NoError(t, device.ReportState(e.ctx, "22.5"))

	// HTTP controller sees the reported value
	entityID := e.findEntity(t, "sensor")
	reading := sensor.Get(e.rest, entityID)
	t.Cleanup(func() { e.rest.Close() })
	waitEntity(t, reading.State, func(s *sensor.State) bool { return s.State == "22.5" },
		"the reported value should reach the HTTP controller")

	// MQTT controller reads the retained state and observes updates
	mqttSensor := sensor.Get(e.mqtt, objectID)
	waitEntity(t, mqttSensor.State, func(s *sensor.State) bool { return s.State == "22.5" },
		"the MQTT controller should read the retained value")

	type change struct{ old, new *sensor.State }
	changes := make(chan change, 16)
	unsubscribe, err := mqttSensor.Subscribe(e.ctx, func(old, new *sensor.State) {
		changes <- change{old: old, new: new}
	})
	require.NoError(t, err)
	t.Cleanup(func() { unsubscribe(context.Background()) })

	require.NoError(t, device.ReportState(e.ctx, "23.1"))
	waitEntity(t, reading.State, func(s *sensor.State) bool { return s.State == "23.1" },
		"the update should converge on the HTTP controller")
	require.Eventually(t, func() bool {
		for {
			select {
			case c := <-changes:
				if c.new != nil && c.new.State == "23.1" {
					return true
				}
			default:
				return false
			}
		}
	}, 20*time.Second, 250*time.Millisecond, "the MQTT subscription should observe the update")

	// device shutdown: unavailable over HTTP
	require.NoError(t, device.Close(e.ctx))
	waitEntity(t, reading.State, func(s *sensor.State) bool { return s.State == "unavailable" },
		"the entity should become unavailable once the device closes")
}

// TestSwitchEndToEnd drives the readwrite-simple class through all three
// roles: HTTP and MQTT controllers command the device, which echoes state.
func TestSwitchEndToEnd(t *testing.T) {
	e := newMQTTTestEnv(t)
	objectID := e.prefix + "/plug"

	device, err := switches.NewDevice(e.ctx, e.mqtt, objectID,
		switches.WithName(e.prefix+" plug"),
		switches.WithDeviceDetails(*e.device()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { device.Delete(context.Background()) })
	device.OnPowerCommand(func(_ context.Context, on bool) error { return device.ReportState(e.ctx, on) })
	require.NoError(t, device.ReportState(e.ctx, false))

	entityID := e.findEntity(t, "switch")
	plug := switches.Get(e.rest, entityID)
	t.Cleanup(func() { e.rest.Close() })
	waitEntity(t, plug.State, func(s *switches.State) bool { return s.State == "off" },
		"the reported state should reach the HTTP controller")

	// HTTP command -> device callback -> echo -> both controllers converge
	require.NoError(t, plug.TurnOn(e.ctx))
	waitEntity(t, plug.State, func(s *switches.State) bool { return s.State == "on" },
		"the turn_on command should round trip through the device")

	mqttPlug := switches.Get(e.mqtt, objectID)
	waitEntity(t, mqttPlug.State, func(s *switches.State) bool { return s.State == "on" },
		"the MQTT controller should see the switch on")

	// MQTT command -> device callback -> echo -> HTTP converges
	require.NoError(t, mqttPlug.TurnOff(e.ctx))
	waitEntity(t, mqttPlug.State, func(s *switches.State) bool { return s.State == "off" },
		"the MQTT controller should see the switch off")
	waitEntity(t, plug.State, func(s *switches.State) bool { return s.State == "off" },
		"the HTTP controller should converge off")
}
