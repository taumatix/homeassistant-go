package mqtt_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/domains/siren"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
)

// Home Assistant's switch and siren read "state_on or payload_on": a config
// which only sets payload_on writes its state with that payload too.

const payloadOnly = `{"command_topic": "set", "state_topic": "state", "payload_on": "1", "payload_off": "0", "state_on": ""}`

func TestSirenStateFallsBackToTheConfiguredPayload(t *testing.T) {
	broker, client := discovered(t, "siren", "alarm", payloadOnly)
	publish := watch(t, broker, siren.Get(client, "alarm").Handle)

	assert.Equal(t, "on", publish("state", "1").new.State)
	assert.Equal(t, "off", publish("state", "0").new.State)
}

func TestSwitchStateFallsBackToTheConfiguredPayload(t *testing.T) {
	broker, client := discovered(t, "switch", "relay", payloadOnly)
	publish := watch(t, broker, switches.Get(client, "relay").Handle)

	assert.Equal(t, "on", publish("state", "1").new.State)
	assert.Equal(t, "off", publish("state", "0").new.State)
}

func TestASetStateOptionWinsOverThePayload(t *testing.T) {
	broker, client := discovered(t, "switch", "relay",
		`{"command_topic": "set", "state_topic": "state", "payload_on": "1", "state_on": "closed"}`)
	publish := watch(t, broker, switches.Get(client, "relay").Handle)

	assert.Equal(t, "on", publish("state", "closed").new.State)
}

func TestServedSirenReportsItsConfiguredPayload(t *testing.T) {
	broker, client := served(t, mqtt.WithTopicRoot("root"))
	device, err := siren.NewDevice(context.Background(), client, "alarm", siren.WithConfig(func(c *siren.Config) {
		c.PayloadOn, c.PayloadOff, c.StateOn = ha.P("1"), ha.P("0"), ha.P("")
	}))
	require.NoError(t, err)

	require.NoError(t, device.ReportState(context.Background(), true))
	broker.AwaitPayload(t, "root/siren/alarm/state", "1")
	require.NoError(t, device.ReportState(context.Background(), false))
	broker.AwaitPayload(t, "root/siren/alarm/state", "0")
}

func TestServedSwitchReportsItsConfiguredPayload(t *testing.T) {
	broker, client := served(t, mqtt.WithTopicRoot("root"))
	device, err := switches.NewDevice(context.Background(), client, "relay", switches.WithConfig(func(c *switches.Config) {
		c.PayloadOn, c.PayloadOff = ha.P("1"), ha.P("0")
	}))
	require.NoError(t, err)

	require.NoError(t, device.ReportState(context.Background(), true))
	broker.AwaitPayload(t, "root/switch/relay/state", "1")
	require.NoError(t, device.ReportState(context.Background(), false))
	broker.AwaitPayload(t, "root/switch/relay/state", "0")
}
