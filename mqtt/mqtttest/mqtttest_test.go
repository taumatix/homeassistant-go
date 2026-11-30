package mqtttest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// TestConsumerRoundTrip uses the exported package the way a consumer does, from
// outside the module's own packages: a real mqtt.Client serves a switch, the
// broker shows what was announced and reported, and a command published by the
// broker reaches the entity's callback.
func TestConsumerRoundTrip(t *testing.T) {
	for _, version := range []mqtt.ProtocolVersion{mqtt.V5, mqtt.V311} {
		t.Run(map[mqtt.ProtocolVersion]string{mqtt.V5: "v5", mqtt.V311: "v311"}[version], func(t *testing.T) {
			ctx := context.Background()
			broker := mqtttest.New(t)
			client := mqtt.NewClient(mqtt.WithBroker(broker.URL()), mqtt.WithClientID("svc"), mqtt.WithProtocolVersion(version))
			require.NoError(t, client.Connect(ctx, nil))
			t.Cleanup(func() { _ = client.Close(ctx) })

			lamp, err := switches.NewDevice(ctx, client, "lamp")
			require.NoError(t, err)

			commands := make(chan bool, 1)
			lamp.OnPowerCommand(func(_ context.Context, on bool) error { commands <- on; return nil })

			ref := lamp.ObjectRef()
			configTopic, err := ref.ConfigTopic(client.DiscoveryPrefix())
			require.NoError(t, err)
			discovery, retained := broker.Retained(configTopic)
			assert.True(t, retained, "discovery config must be retained")
			assert.Contains(t, discovery, `"unique_id":"lamp"`)

			require.NoError(t, lamp.ReportState(ctx, true))
			broker.AwaitPayload(t, *lamp.Config().StateTopic, "ON")
			require.NoError(t, lamp.ReportState(ctx, false))
			broker.AwaitPayload(t, *lamp.Config().StateTopic, "OFF")

			broker.Publish(t, lamp.Config().CommandTopic, "ON", false)
			assert.True(t, <-commands)
		})
	}
}

func TestRetainedClearsOnEmptyPayload(t *testing.T) {
	broker := mqtttest.New(t)
	broker.Publish(t, "a/b", "x", true)
	got, ok := broker.Retained("a/b")
	assert.True(t, ok)
	assert.Equal(t, "x", got)
	broker.Publish(t, "a/b", "", true)
	_, ok = broker.Retained("a/b")
	assert.False(t, ok)
}
