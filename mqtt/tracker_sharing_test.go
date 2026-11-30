package mqtt

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/entity"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

var twoTopics = &entity.Description{Domain: "switch", MQTT: entity.MQTTState{Topics: []entity.StateTopic{
	{TopicKey: "state_topic", Decode: entity.RawState()},
	{TopicKey: "mode_topic", Decode: entity.Text("mode")},
}}}

func twoTopicEntity(t *testing.T) (*mqtttest.Broker, *Client) {
	t.Helper()
	broker := mqtttest.New(t)
	client := connectClient(t, broker, V5, "trackers")
	broker.Publish(t, "homeassistant/switch/relay/config", `{"state_topic": "relay/state", "mode_topic": "relay/mode"}`, true)
	broker.Publish(t, "relay/state", "on", true)
	return broker, client
}

// listeners counts the callbacks registered for a topic filter.
func listeners(c *Client, filter string) int { return len(c.snapshotSubscriptions()[filter]) }

func TestAFailedTrackerLeavesNoSubscriptionBehind(t *testing.T) {
	broker, client := twoTopicEntity(t)
	broker.DenySubscribe("relay/mode")
	link := client.Entity(twoTopics, "relay")

	for range 3 {
		_, err := link.Snapshot(t.Context())
		require.ErrorContains(t, err, "relay/mode")
	}

	assert.Zero(t, listeners(client, "relay/state"))
	broker.AllowSubscribe("relay/mode")
	snapshot, err := link.Snapshot(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "on", snapshot.State)
	assert.Equal(t, 1, listeners(client, "relay/state"))
}

// The broker sends a retained state once, when its filter is first subscribed,
// so every handle on an entity has to read from the same tracker.
func TestHandlesOnOneEntityShareItsState(t *testing.T) {
	_, client := twoTopicEntity(t)

	for range 5 {
		snapshot, err := client.Entity(twoTopics, "relay").Snapshot(t.Context())
		require.NoError(t, err)
		require.Equal(t, "on", snapshot.State)
	}

	assert.Equal(t, 1, listeners(client, "relay/state"))
	assert.Equal(t, 1, listeners(client, "relay/mode"))
}

// Devices republish their config, on a rename or a firmware update, without
// moving their topics: the broker then sends no state again.
func TestAConfigChangeKeepingTheTopicsKeepsTheState(t *testing.T) {
	broker, client := twoTopicEntity(t)
	_, err := client.Entity(twoTopics, "relay").Snapshot(t.Context())
	require.NoError(t, err)

	broker.Publish(t, "homeassistant/switch/relay/config",
		`{"state_topic": "relay/state", "mode_topic": "relay/mode", "name": "Renamed"}`, true)
	require.Eventually(t, func() bool {
		config, err := client.discoveredConfig(t.Context(), "switch", "relay")
		require.NoError(t, err)
		name, _ := config.String("name")
		return name == "Renamed"
	}, 10*time.Second, 20*time.Millisecond)
	snapshot, err := client.Entity(twoTopics, "relay").Snapshot(t.Context())

	require.NoError(t, err)
	assert.Equal(t, "on", snapshot.State)
	assert.Equal(t, 1, listeners(client, "relay/state"))
}

// A program polling State through fresh handles must not repeat the warning.
func TestAnUnreadableOptionIsLoggedOncePerConfig(t *testing.T) {
	broker, client := twoTopicEntity(t)
	logged := &bytes.Buffer{}
	client.SetLogger(slog.New(slog.NewTextHandler(logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
	seeded := &entity.Description{Domain: "switch", MQTT: entity.MQTTState{
		Seeds: []entity.Seed{{ConfigKey: "step", Attribute: "step", Type: entity.SeedNumber}},
	}}
	// At QoS 0, for the reason given at TestABurstOfRetainedDiscoveryConfigsLosesNone.
	require.NoError(t, client.Publish(t.Context(), "homeassistant/switch/seeded/config", []byte(`{"step": "small"}`), 0, true))
	require.Eventually(t, func() bool {
		_, ok := broker.Retained("homeassistant/switch/seeded/config")
		return ok
	}, 10*time.Second, 5*time.Millisecond)

	for range 3 {
		_, err := client.Entity(seeded, "seeded").Snapshot(t.Context())
		require.NoError(t, err)
	}

	assert.Equal(t, 1, strings.Count(logged.String(), "of the wrong type"))
}

func TestAHandleTakenAfterAConfigChangeFollowsTheNewTopics(t *testing.T) {
	broker, client := twoTopicEntity(t)
	_, err := client.Entity(twoTopics, "relay").Snapshot(t.Context())
	require.NoError(t, err)

	broker.Publish(t, "homeassistant/switch/relay/config", `{"state_topic": "relay/state2"}`, true)
	broker.Publish(t, "relay/state2", "off", true)

	require.Eventually(t, func() bool {
		snapshot, err := client.Entity(twoTopics, "relay").Snapshot(t.Context())
		require.NoError(t, err)
		return snapshot.State == "off"
	}, 10*time.Second, 20*time.Millisecond)
}
