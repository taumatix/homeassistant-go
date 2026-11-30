package mqtt_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// served is a broker and a connected client to serve devices from.
func served(t *testing.T, options ...mqtt.Option) (*mqtttest.Broker, *mqtt.Client) {
	t.Helper()
	broker := mqtttest.New(t)
	return broker, mqtt.ConnectClient(t, broker, mqtt.V5, "device", options...)
}

// receive returns the next value of a callback, failing when none arrives.
func receive[T any](t *testing.T, values <-chan T) T {
	t.Helper()
	select {
	case v := <-values:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("no callback")
		var zero T
		return zero
	}
}

func TestNewClimateDeviceConfigDefaults(t *testing.T) {
	_, client := served(t)

	device, err := climate.NewDevice(t.Context(), client, "living_room")

	require.NoError(t, err)
	assert.Equal(t, ha.ObjectRef{Component: "climate", ObjectID: "living_room"}, device.ObjectRef())
	config := device.Config()
	assert.Equal(t, "living_room", *config.Name)
	assert.Equal(t, "living_room", *config.UniqueId)
	assert.Equal(t, "homeassistant-go/climate/living_room/mode/set", *config.ModeCommandTopic)
	assert.Equal(t, "homeassistant-go/climate/living_room/mode/state", *config.ModeStateTopic)
	assert.Equal(t, "homeassistant-go/climate/living_room/temperature/set", *config.TemperatureCommandTopic)
	assert.Equal(t, "homeassistant-go/climate/living_room/current_temperature/state", *config.CurrentTemperatureTopic)
	assert.Equal(t, "homeassistant-go/climate/living_room/availability", *config.AvailabilityTopic)
	// optional features stay disabled without their options
	assert.Nil(t, config.FanModeCommandTopic)
	assert.Nil(t, config.PresetModeCommandTopic)
	assert.Nil(t, config.SwingModeCommandTopic)
	assert.Nil(t, config.TargetHumidityCommandTopic)
}

func TestNewClimateDeviceConfigOptions(t *testing.T) {
	_, client := served(t)

	device, err := climate.NewDevice(t.Context(), client, "node/living_room",
		climate.WithName("Living Room HVAC"),
		climate.WithHVACModes(climate.HVACModeOff, climate.HVACModeHeat),
		climate.WithFanModes(climate.FanModeLow, climate.FanModeHigh),
		climate.WithPresetModes("eco", "comfort"),
		climate.WithSwingModes(climate.SwingModeOn, climate.SwingModeOff),
		climate.WithTemperatureLimits(5, 30),
		climate.WithHumidity(30, 70),
		climate.WithConfig(func(config *climate.Config) {
			config.ModeStateTopic = ha.P("custom/mode/state")
		}),
	)

	require.NoError(t, err)
	assert.Equal(t, ha.ObjectRef{Component: "climate", NodeID: "node", ObjectID: "living_room"}, device.ObjectRef())
	config := device.Config()
	assert.Equal(t, "Living Room HVAC", *config.Name)
	assert.Equal(t, "node_living_room", *config.UniqueId)
	assert.Equal(t, []string{"off", "heat"}, config.Modes)
	assert.Equal(t, []string{"low", "high"}, config.FanModes)
	assert.Equal(t, []string{"eco", "comfort"}, config.PresetModes)
	assert.Equal(t, 5.0, *config.MinTemp)
	assert.Equal(t, 30.0, *config.MaxTemp)
	// option-provided topics win over derived defaults
	assert.Equal(t, "custom/mode/state", *config.ModeStateTopic)
	// feature topics derive from the node-qualified object id
	assert.Equal(t, "homeassistant-go/climate/node/living_room/fan_mode/set", *config.FanModeCommandTopic)
	assert.Equal(t, "homeassistant-go/climate/node/living_room/preset_mode/state", *config.PresetModeStateTopic)
	assert.Equal(t, "homeassistant-go/climate/node/living_room/swing_mode/set", *config.SwingModeCommandTopic)
	assert.Equal(t, "homeassistant-go/climate/node/living_room/target_humidity/set", *config.TargetHumidityCommandTopic)
	assert.Equal(t, "homeassistant-go/climate/node/living_room/current_humidity/state", *config.CurrentHumidityTopic)
}

func TestNewClimateDeviceRejectsInvalidID(t *testing.T) {
	_, client := served(t)

	_, err := climate.NewDevice(t.Context(), client, "living room")
	assert.Error(t, err)
	_, err = climate.NewDevice(t.Context(), client, "a/b/c")
	assert.Error(t, err)
}

func TestClimateDeviceDispatch(t *testing.T) {
	failures := make(chan error, 8)
	broker, client := served(t, mqtt.WithOnError(func(err error) { failures <- err }))
	device, err := climate.NewDevice(t.Context(), client, "living_room",
		climate.WithFanModes(climate.FanModeLow, climate.FanModeHigh))
	require.NoError(t, err)
	config := device.Config()

	// commands without a registered handler are ignored
	broker.Publish(t, *config.ModeCommandTopic, "heat", false)
	time.Sleep(200 * time.Millisecond)

	modes := make(chan climate.HVACMode, 4)
	device.OnHVACModeCommand(func(_ context.Context, mode climate.HVACMode) error {
		modes <- mode
		return nil
	})
	fanModes := make(chan climate.FanMode, 4)
	device.OnFanModeCommand(func(_ context.Context, mode climate.FanMode) error {
		fanModes <- mode
		return nil
	})
	temperatures := make(chan float64, 4)
	device.OnTemperatureCommand(func(_ context.Context, temperature float64) error {
		temperatures <- temperature
		return nil
	})
	powers := make(chan bool, 4)
	device.OnPowerCommand(func(_ context.Context, on bool) error {
		powers <- on
		return nil
	})

	broker.Publish(t, *config.ModeCommandTopic, "heat", false)
	assert.Equal(t, climate.HVACModeHeat, receive(t, modes))
	broker.Publish(t, *config.FanModeCommandTopic, "low", false)
	assert.Equal(t, climate.FanModeLow, receive(t, fanModes))
	broker.Publish(t, *config.TemperatureCommandTopic, "21.5", false)
	assert.Equal(t, 21.5, receive(t, temperatures))
	broker.Publish(t, *config.PowerCommandTopic, "ON", false)
	assert.True(t, receive(t, powers))
	broker.Publish(t, *config.PowerCommandTopic, "OFF", false)
	assert.False(t, receive(t, powers))
	assert.Empty(t, failures)

	broker.Publish(t, *config.PowerCommandTopic, "BLINK", false)
	assert.ErrorContains(t, receive(t, failures), `unexpected power payload "BLINK"`)
	broker.Publish(t, *config.TemperatureCommandTopic, "warm", false)
	assert.ErrorContains(t, receive(t, failures), `unexpected numeric payload "warm"`)
	assert.Empty(t, powers)
	assert.Empty(t, temperatures)
	assert.Empty(t, modes)
}
