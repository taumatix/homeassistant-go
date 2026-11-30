package mqtt

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatchTopicFilter(t *testing.T) {
	tests := []struct {
		topic  string
		filter string
		want   bool
	}{
		{"a/b/c", "a/b/c", true},
		{"a/b/c", "a/+/c", true},
		{"a/b/c", "+/+/+", true},
		{"a/b/c", "a/#", true},
		{"a/b/c", "#", true},
		{"a/b/c", "a/b/#", true},
		{"a/b", "a/b/#", true},
		{"a/b/c", "a/b", false},
		{"a/b", "a/b/c", false},
		{"a/b/c", "a/+", false},
		{"a/b/c", "b/#", false},
		{"a/b/c", "a/#/c", false},
	}
	for _, test := range tests {
		assert.Equal(t, test.want, matchTopicFilter(test.topic, test.filter), "topic %q filter %q", test.topic, test.filter)
	}
}

func TestMessageJSON(t *testing.T) {
	message := Message{Topic: "a/b", Payload: []byte(`{"state":"on","brightness":128}`)}
	var decoded struct {
		State      string `json:"state"`
		Brightness int    `json:"brightness"`
	}
	require.NoError(t, message.JSON(&decoded))
	assert.Equal(t, "on", decoded.State)
	assert.Equal(t, 128, decoded.Brightness)

	raw := Message{Topic: "a/b", Payload: []byte("ON")}
	var v any
	assert.Error(t, raw.JSON(&v))
}

// dispatch must deliver raw (non-JSON) payloads untouched to all matching
// callbacks.
func TestDispatchRawPayloads(t *testing.T) {
	c := NewClient()

	var mutex sync.Mutex
	received := map[string][]Message{}
	for _, sub := range []struct {
		name   string
		filter string
	}{
		{"exact", "device/switch/set"},
		{"wildcard", "device/+/set"},
		{"other", "device/light/set"},
	} {
		_, err := c.Subscribe(context.Background(), sub.filter, func(message Message) error {
			mutex.Lock()
			defer mutex.Unlock()
			received[sub.name] = append(received[sub.name], message)
			return nil
		})
		require.NoError(t, err)
	}

	manager := &streamingManager{subscriptions: c.subscriptions, log: slog.New(slog.DiscardHandler)}
	for _, payload := range []string{"ON", "22.5", `{"state":"ON"}`} {
		require.NoError(t, manager.dispatch("device/switch/set", []byte(payload)))
	}

	// Delivery is asynchronous, one ordered worker per subscription.
	require.Eventually(t, func() bool {
		mutex.Lock()
		defer mutex.Unlock()
		return len(received["exact"]) == 3 && len(received["wildcard"]) == 3
	}, 5*time.Second, time.Millisecond)
	mutex.Lock()
	defer mutex.Unlock()
	assert.Empty(t, received["other"])

	assert.Equal(t, "ON", string(received["exact"][0].Payload))
	assert.Equal(t, "22.5", string(received["exact"][1].Payload))
	assert.Equal(t, `{"state":"ON"}`, string(received["exact"][2].Payload))
	assert.Equal(t, "device/switch/set", received["exact"][0].Topic)
}

// The streaming manager diffs consecutive subscription snapshots to decide
// which topics to (un)subscribe at the broker. If it shared the client's live
// map, later subscriptions would never be seen as new and never reach the
// broker.
func TestSubscriptionSnapshotsAreIsolated(t *testing.T) {
	c := NewClient()
	callback := func(message Message) error { return nil }

	_, err := c.Subscribe(context.Background(), "topic/one", callback)
	require.NoError(t, err)

	first := c.snapshotSubscriptions()
	require.Contains(t, first, "topic/one")

	_, err = c.Subscribe(context.Background(), "topic/two", callback)
	require.NoError(t, err)

	// the earlier snapshot must not have been mutated by the new subscription
	assert.NotContains(t, first, "topic/two")
	second := c.snapshotSubscriptions()
	assert.Contains(t, second, "topic/one")
	assert.Contains(t, second, "topic/two")

	// a manager diffing the two snapshots detects the topic to subscribe
	manager := &streamingManager{subscriptions: first}
	require.NoError(t, manager.updateSubscriptions(context.Background(), second))
	assert.Contains(t, manager.subscriptions, "topic/two")
}

func TestSubscribeRegistry(t *testing.T) {
	c := NewClient()

	sub1, err := c.Subscribe(context.Background(), "a/b", func(message Message) error { return nil })
	require.NoError(t, err)
	sub2, err := c.Subscribe(context.Background(), "a/b", func(message Message) error { return nil })
	require.NoError(t, err)

	require.Len(t, c.subscriptions["a/b"], 2)

	require.NoError(t, c.Unsubscribe(context.Background(), sub1))
	require.Len(t, c.subscriptions["a/b"], 1)

	require.NoError(t, c.Unsubscribe(context.Background(), sub2))
	assert.NotContains(t, c.subscriptions, "a/b")

	_, err = c.Subscribe(context.Background(), "a/b", nil)
	assert.Error(t, err)
	assert.Error(t, c.Unsubscribe(context.Background(), nil))
}
