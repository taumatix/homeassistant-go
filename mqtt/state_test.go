package mqtt

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

func TestStateOptionsFollowSettingsAndOverrides(t *testing.T) {
	c := NewClient()
	assert.Equal(t, stateOptions{qos: 1, retain: true}, c.stateOptions(nil), "defaults are unchanged")

	c.SetStateQoS(0)
	c.SetStateRetain(false)
	assert.Equal(t, stateOptions{qos: 0, retain: false}, c.stateOptions(nil))
	assert.Equal(t, stateOptions{qos: 2, retain: true}, c.stateOptions([]StateOption{StateQoSOf(2), StateRetained(true)}))
}

// A retained state is replayed to a subscriber that arrives later; an
// unretained one is not. That is what lets a state with expire_after avoid
// being replayed after it expired.
func TestPublishStateRetention(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			c := connectClient(t, broker, version, "ha-state-"+protocolName(version))

			require.NoError(t, c.PublishState(context.Background(), "s/retained", []byte("on")))
			require.NoError(t, c.PublishState(context.Background(), "s/volatile", []byte("on"), StateRetained(false)))
			broker.AwaitPayload(t, "s/volatile", "on")

			late := connectClient(t, broker, version, "ha-state-late-"+protocolName(version))
			got := make(chan Message, 4)
			_, err := late.Subscribe(context.Background(), "s/#", func(m Message) error { got <- m; return nil })
			require.NoError(t, err)

			assert.Equal(t, "s/retained", awaitMessage(t, got, "the retained state replayed").Topic)
			// The on-connect resubscribe can race Subscribe and send the filter
			// twice, so the retained state may legitimately arrive twice; only
			// the unretained topic must never show up.
			deadline := time.After(300 * time.Millisecond)
			for done := false; !done; {
				select {
				case m := <-got:
					assert.Equal(t, "s/retained", m.Topic, "unretained state was replayed")
				case <-deadline:
					done = true
				}
			}
		})
	}
}

func TestReportAvailabilityHonoursPayloads(t *testing.T) {
	broker := mqtttest.New(t)
	c := connectClient(t, broker, V5, "ha-avail")
	topic := "dev/avail"

	d := &Device{c: c, ref: ha.ObjectRef{Component: "switch", ObjectID: "x"}, spec: DeviceSpec{AvailabilityTopic: topic}}
	require.NoError(t, d.ReportAvailability(context.Background(), true))
	broker.AwaitPayload(t, topic, "online")
	require.NoError(t, d.ReportAvailability(context.Background(), false))
	broker.AwaitPayload(t, topic, "offline")

	d.spec.PayloadAvailable, d.spec.PayloadNotAvailable = "UP", "DOWN"
	require.NoError(t, d.ReportAvailability(context.Background(), true))
	broker.AwaitPayload(t, topic, "UP")
	require.NoError(t, d.ReportAvailability(context.Background(), false))
	broker.AwaitPayload(t, topic, "DOWN")
}

func TestTopicRootAndBaseTopic(t *testing.T) {
	c := NewClient()
	assert.Equal(t, "homeassistant-go", c.TopicRoot())
	ref := ha.ObjectRef{Component: "light", ObjectID: "lamp"}
	assert.Equal(t, "homeassistant-go/light/lamp", c.BaseTopic(ref))

	c.SetTopicRoot("/site-a/")
	assert.Equal(t, "site-a", c.TopicRoot())
	ref.NodeID = "hub"
	assert.Equal(t, "site-a/light/hub/lamp", c.BaseTopic(ref), "follows the live setting")

	assert.Equal(t, "acme", NewClient(WithTopicRoot("acme")).TopicRoot())
}
