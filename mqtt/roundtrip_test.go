package mqtt

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// protocolVersions is the pair every round-trip behaviour below must hold
// for: switching the wire protocol must not change what a caller observes
// through Client's public API.
var protocolVersions = []ProtocolVersion{V5, V311}

func protocolName(v ProtocolVersion) string {
	if v == V311 {
		return "v311"
	}
	return "v5"
}

// connectClient connects a Client against broker under the given protocol
// version and registers its cleanup. clientID must be unique per broker: the
// Last Will test relies on being able to name a single connection to kill.
func connectClient(t *testing.T, broker *mqtttest.Broker, version ProtocolVersion, clientID string, extra ...Option) *Client {
	t.Helper()
	options := append([]Option{
		WithBroker(broker.URL()),
		WithClientID(clientID),
		WithProtocolVersion(version),
	}, extra...)

	c := NewClient(options...)
	require.NoError(t, c.Connect(context.Background(), nil))
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

// awaitMessage waits for a message on received, failing the test if none
// arrives -- used instead of a bare channel receive so a broken delivery path
// fails with a clear message instead of hanging until the suite timeout.
func awaitMessage(t *testing.T, received <-chan Message, why string) Message {
	t.Helper()
	select {
	case msg := <-received:
		return msg
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", why)
		return Message{}
	}
}

func TestPublishSubscribeRoundTrip(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			publisher := connectClient(t, broker, version, "publisher")
			subscriber := connectClient(t, broker, version, "subscriber")

			received := make(chan Message, 1)
			_, err := subscriber.Subscribe(context.Background(), "roundtrip/topic", func(m Message) error {
				received <- m
				return nil
			})
			require.NoError(t, err)

			require.NoError(t, publisher.Publish(context.Background(), "roundtrip/topic", []byte("hello"), 1, false))

			msg := awaitMessage(t, received, "the published message")
			assert.Equal(t, "roundtrip/topic", msg.Topic)
			assert.Equal(t, "hello", string(msg.Payload))
		})
	}
}

// TestRetainedPublishReachesLateSubscriber is non-negotiable: Home Assistant
// MQTT discovery configs are published retained (PublishDiscovery), and HA
// loses every entity on restart if a subscriber that arrives after the
// publish does not get it.
func TestRetainedPublishReachesLateSubscriber(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			publisher := connectClient(t, broker, version, "publisher")

			require.NoError(t, publisher.Publish(context.Background(), "retained/topic", []byte("state"), 1, true))

			// The subscriber connects only now, after the retained publish
			// already completed -- it must still see the message.
			subscriber := connectClient(t, broker, version, "subscriber")
			received := make(chan Message, 1)
			_, err := subscriber.Subscribe(context.Background(), "retained/topic", func(m Message) error {
				received <- m
				return nil
			})
			require.NoError(t, err)

			msg := awaitMessage(t, received, "the retained message")
			assert.Equal(t, "state", string(msg.Payload))
		})
	}
}

// TestLastWillDeliveredOnUncleanDisconnect fires the will by killing the raw
// TCP connection rather than calling Close: a clean Close always sends
// DISCONNECT first, which clears the pending will before the connection
// drops (MQTT-3.14.4-3), so only an unannounced drop exercises this path.
func TestLastWillDeliveredOnUncleanDisconnect(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			willClientID := "will-client"
			connectClient(t, broker, version, willClientID, WithWill(Will{
				Topic:   "will/topic",
				Payload: []byte("gone"),
				QoS:     1,
				Retain:  false,
			}))

			subscriber := connectClient(t, broker, version, "subscriber")
			received := make(chan Message, 1)
			_, err := subscriber.Subscribe(context.Background(), "will/topic", func(m Message) error {
				received <- m
				return nil
			})
			require.NoError(t, err)

			broker.KillConnection(t, willClientID)

			msg := awaitMessage(t, received, "the Last Will")
			assert.Equal(t, "gone", string(msg.Payload))
		})
	}
}
