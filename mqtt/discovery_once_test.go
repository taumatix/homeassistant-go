package mqtt_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/light"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// watchDiscovery records every publish on the discovery config topics, the way
// Home Assistant sees them.
func watchDiscovery(t *testing.T, c *mqtt.Client) func() []mqtt.Message {
	t.Helper()
	var mu sync.Mutex
	var seen []mqtt.Message
	for _, filter := range []string{"homeassistant/+/+/config", "homeassistant/+/+/+/config"} {
		_, err := c.Subscribe(context.Background(), filter, func(m mqtt.Message) error {
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, m)
			return nil
		})
		require.NoError(t, err)
	}
	return func() []mqtt.Message {
		time.Sleep(500 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		return append([]mqtt.Message(nil), seen...)
	}
}

func TestDiscoveryIsPublishedOnceAndValid(t *testing.T) {
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			client := mqtt.ConnectClient(t, broker, version, "device")
			homeAssistant := mqtt.ConnectClient(t, broker, version, "homeassistant")
			published := watchDiscovery(t, homeAssistant)

			_, err := light.NewDevice(context.Background(), client, "lamp")
			require.NoError(t, err)

			configs := published()
			require.Len(t, configs, 1, "discovery must be published exactly once")
			var fields map[string]any
			require.NoError(t, json.Unmarshal(configs[0].Payload, &fields))
			for key, value := range fields {
				if s, ok := value.(string); ok {
					assert.NotEmpty(t, s, "%s must not be empty", key)
				}
			}
		})
	}
}
