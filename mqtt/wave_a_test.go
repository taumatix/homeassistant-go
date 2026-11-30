package mqtt_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/button"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
)

// The device side of a read-write power entity: default topics and on/off
// command dispatch.
func TestSwitchDeviceConfigAndDispatch(t *testing.T) {
	failures := make(chan error, 4)
	broker, client := served(t, mqtt.WithOnError(func(err error) { failures <- err }))
	device, err := switches.NewDevice(t.Context(), client, "plug")
	require.NoError(t, err)
	config := device.Config()
	assert.Equal(t, "homeassistant-go/switch/plug/set", config.CommandTopic)
	require.NotNil(t, config.StateTopic)
	assert.Equal(t, "homeassistant-go/switch/plug/state", *config.StateTopic)
	require.NotNil(t, config.AvailabilityTopic)

	states := make(chan bool, 4)
	device.OnPowerCommand(func(_ context.Context, on bool) error {
		states <- on
		return nil
	})
	broker.Publish(t, config.CommandTopic, "ON", false)
	assert.True(t, receive(t, states))
	broker.Publish(t, config.CommandTopic, "OFF", false)
	assert.False(t, receive(t, states))
	broker.Publish(t, config.CommandTopic, "BLINK", false)
	assert.Error(t, receive(t, failures))
	assert.Empty(t, states)
}

// A command-only entity: only payload_press on the command topic presses.
func TestButtonDeviceDispatch(t *testing.T) {
	broker, client := served(t)
	device, err := button.NewDevice(t.Context(), client, "doorbell")
	require.NoError(t, err)
	assert.Equal(t, "homeassistant-go/button/doorbell/press/set", device.Config().CommandTopic)

	presses := make(chan struct{}, 4)
	device.OnPressCommand(func(context.Context) error {
		presses <- struct{}{}
		return nil
	})
	broker.Publish(t, device.Config().CommandTopic, "anything", false)
	broker.Publish(t, device.Config().CommandTopic, "PRESS", false)

	receive(t, presses)
	time.Sleep(200 * time.Millisecond)
	assert.Empty(t, presses, "a payload other than payload_press must not press")
}
