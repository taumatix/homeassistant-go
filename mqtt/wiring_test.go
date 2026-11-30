package mqtt_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// TestGeneratedDeviceFollowsTopicRoot: topics announced by a generated device
// start with the client's topic root, with and without a node id.
func TestGeneratedDeviceFollowsTopicRoot(t *testing.T) {
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			client := mqtt.ConnectClient(t, broker, version, "device", mqtt.WithTopicRoot("x"))

			plain, err := switches.NewDevice(context.Background(), client, "plug")
			require.NoError(t, err)
			assert.Equal(t, "x/switch/plug/set", plain.Config().CommandTopic)
			assert.Equal(t, "x/switch/plug/state", *plain.Config().StateTopic)
			assert.Equal(t, "x/switch/plug/availability", *plain.Config().AvailabilityTopic)

			noded, err := switches.NewDevice(context.Background(), client, "hall/lamp")
			require.NoError(t, err)
			assert.Equal(t, "x/switch/hall/lamp/set", noded.Config().CommandTopic)
		})
	}
}

func TestGeneratedDeviceDefaultTopicRootUnchanged(t *testing.T) {
	broker := mqtttest.New(t)
	client := mqtt.ConnectClient(t, broker, mqtt.V311, "device")
	d, err := switches.NewDevice(context.Background(), client, "hall/plug")
	require.NoError(t, err)
	assert.Equal(t, "homeassistant-go/switch/hall/plug/set", d.Config().CommandTopic)
}

// TestGeneratedReportUsesPayloadAvailableAndOptions drives the availability
// payloads and the trailing StateOption over a real broker.
func TestGeneratedReportUsesPayloadAvailableAndOptions(t *testing.T) {
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			client := mqtt.ConnectClient(t, broker, version, "device")
			homeAssistant := mqtt.ConnectClient(t, broker, version, "homeassistant")

			got := make(chan mqtt.Message, 16)
			_, err := homeAssistant.Subscribe(context.Background(), "homeassistant-go/#", func(m mqtt.Message) error {
				got <- m
				return nil
			})
			require.NoError(t, err)

			d, err := switches.NewDevice(context.Background(), client, "plug", switches.WithConfig(func(c *switches.Config) {
				c.PayloadAvailable = ha.P("UP")
				c.PayloadNotAvailable = ha.P("DOWN")
			}))
			require.NoError(t, err)

			m := awaitTopic(t, got, "homeassistant-go/switch/plug/availability")
			assert.Equal(t, "UP", string(m.Payload))

			require.NoError(t, d.ReportAvailability(context.Background(), false))
			m = awaitTopic(t, got, "homeassistant-go/switch/plug/availability")
			assert.Equal(t, "DOWN", string(m.Payload))

			require.NoError(t, d.ReportState(context.Background(), true, mqtt.StateRetained(false)))
			m = awaitTopic(t, got, "homeassistant-go/switch/plug/state")
			assert.Equal(t, "ON", string(m.Payload))

			// a late subscriber sees only what was retained
			late := func() []mqtt.Message {
				ch := make(chan mqtt.Message, 16)
				sub, err := homeAssistant.Subscribe(context.Background(), "homeassistant-go/switch/plug/state", func(m mqtt.Message) error {
					ch <- m
					return nil
				})
				require.NoError(t, err)
				time.Sleep(300 * time.Millisecond)
				require.NoError(t, homeAssistant.Unsubscribe(context.Background(), sub))
				var out []mqtt.Message
				for {
					select {
					case m := <-ch:
						out = append(out, m)
					default:
						return out
					}
				}
			}
			assert.Empty(t, late(), "StateRetained(false) must not retain")
			require.NoError(t, d.ReportState(context.Background(), false))
			time.Sleep(100 * time.Millisecond)
			last := late()
			require.NotEmpty(t, last, "default state is retained")
			assert.Equal(t, "OFF", string(last[len(last)-1].Payload))
		})
	}
}

func awaitTopic(t *testing.T, got <-chan mqtt.Message, topic string) mqtt.Message {
	t.Helper()
	for {
		m := mqtt.AwaitMessage(t, got, topic)
		if strings.EqualFold(m.Topic, topic) {
			return m
		}
	}
}
