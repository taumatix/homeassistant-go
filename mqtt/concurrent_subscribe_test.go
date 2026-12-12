package mqtt

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// Subscribe takes its copy of the registry and then queues for the update lock.
// A copy made before another Subscribe registered its topic, applied after that
// one, took the newer subscription away from the broker and from the client.
func TestConcurrentSubscribesKeepEveryTopic(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			c := connectClient(t, broker, version, "ha-concurrent-"+protocolName(version))

			const topics = 200
			var mu sync.Mutex
			got := map[string]int{}
			var wg sync.WaitGroup
			for i := range topics {
				wg.Add(1)
				go func() {
					defer wg.Done()
					topic := fmt.Sprintf("concurrent/%d", i)
					_, err := c.Subscribe(context.Background(), topic, func(m Message) error {
						mu.Lock()
						got[m.Topic]++
						mu.Unlock()
						return nil
					})
					assert.NoError(t, err, topic)
				}()
			}
			wg.Wait()

			installed, _ := c.streaming.Load().registered()
			assert.Len(t, installed, topics, "the client holds %d topics but the connection serves %d", len(c.snapshotSubscriptions()), len(installed))

			for i := range topics {
				broker.Publish(t, fmt.Sprintf("concurrent/%d", i), "x", false)
			}
			require.Eventually(t, func() bool {
				mu.Lock()
				defer mu.Unlock()
				return len(got) == topics
			}, 10*time.Second, 20*time.Millisecond, "a topic never delivered")
		})
	}
}

// The invariant behind it, which a stress run does not reach on demand: the registry an update
// applies is copied once the update lock is held, and a failed update takes its registration back
// before the next one copies.
func TestAnUpdateCopiesTheRegistryUnderTheUpdateLock(t *testing.T) {
	broker := mqtttest.New(t)
	c := connectClient(t, broker, V5, "ha-update-lock")
	manager := c.streaming.Load()

	heldWhenCopied := false
	require.NoError(t, manager.update(context.Background(), func() registry {
		heldWhenCopied = !manager.updating.TryLock()
		return registry{}
	}, nil))
	assert.True(t, heldWhenCopied, "the registry was copied before the update lock was taken")

	broker.DenySubscribe("denied/topic")
	_, err := c.Subscribe(context.Background(), "denied/topic", func(Message) error { return nil })
	require.Error(t, err)
	assert.Empty(t, c.snapshotSubscriptions(), "a refused subscription stayed registered")
}
