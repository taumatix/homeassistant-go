package mqtt_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// A retained discovery config is sent once, when its filter is subscribed: one
// the client drops is lost until something announces it again.
func TestABurstOfRetainedDiscoveryConfigsLosesNone(t *testing.T) {
	const configs = 3000
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			announcer := mqtt.ConnectClient(t, broker, mqtt.V5, "announcer-"+mqtt.ProtocolName(version))
			// At QoS 0: the test broker refuses a SUBSCRIBE whose packet id one of
			// its own unacknowledged QoS 1 messages uses.
			for i := range configs {
				require.NoError(t, announcer.Publish(t.Context(), fmt.Sprintf("homeassistant/switch/relay%d/config", i),
					fmt.Appendf(nil, `{"command_topic": "relay/%d/set", "unique_id": "relay%d"}`, i, i), 0, true))
			}
			last := fmt.Sprintf("homeassistant/switch/relay%d/config", configs-1)
			require.Eventually(t, func() bool { _, ok := broker.Retained(last); return ok }, 10*time.Second, 10*time.Millisecond)
			client := mqtt.ConnectClient(t, broker, version, "burst-"+mqtt.ProtocolName(version))

			var found []*switches.Entity
			assert.Eventually(t, func() bool {
				var err error
				found, err = switches.List(t.Context(), client)
				require.NoError(t, err)
				return len(found) == configs
			}, 15*time.Second, 200*time.Millisecond)

			assert.Len(t, found, configs)
			require.NoError(t, client.Err())
		})
	}
}
