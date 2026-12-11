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

const burst = 1000

// heldCallback counts what it is given, and holds the first message until released.
type heldCallback struct {
	mu      sync.Mutex
	seen    map[string]bool
	release chan struct{}
}

func newHeldCallback(t *testing.T) (*heldCallback, func()) {
	h := &heldCallback{seen: map[string]bool{}, release: make(chan struct{})}
	var once sync.Once
	let := func() { once.Do(func() { close(h.release) }) }
	t.Cleanup(let)
	return h, let
}

func (h *heldCallback) call(m Message) error {
	<-h.release
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen[m.Topic] = true
	return nil
}

func (h *heldCallback) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.seen)
}

func retainedBurst(t *testing.T) *mqtttest.Broker {
	broker := mqtttest.New(t)
	for i := range burst {
		broker.Publish(t, fmt.Sprintf("burst/%d", i), "x", true)
	}
	return broker
}

// A broker sends a retained message once, so a burst of them on a wildcard must
// not be thinned out while the callback is busy.
func TestSubscribeUnboundedLosesNoneOfARetainedBurst(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := retainedBurst(t)
			c := connectClient(t, broker, version, "ha-unbounded-"+protocolName(version))
			held, release := newHeldCallback(t)

			_, err := c.SubscribeUnbounded(context.Background(), "burst/+", held.call)
			require.NoError(t, err)
			time.Sleep(300 * time.Millisecond) // let the burst arrive while the callback is held
			release()

			assert.Eventually(t, func() bool { return held.count() == burst }, 10*time.Second, 10*time.Millisecond,
				"received %d of %d", held.count(), burst)
		})
	}
}

// Subscribe keeps its bounded queue, and now says what it dropped.
func TestWithOnDropReportsWhatSubscribeDropped(t *testing.T) {
	broker := retainedBurst(t)
	c := connectClient(t, broker, V5, "ha-ondrop")
	var mu sync.Mutex
	var last Drop
	c.SetOnDrop(func(d Drop) {
		mu.Lock()
		defer mu.Unlock()
		last = d
	})
	held, release := newHeldCallback(t)

	_, err := c.Subscribe(context.Background(), "burst/+", held.call)
	require.NoError(t, err)

	// One message is in the callback and 256 wait; the rest are dropped.
	const dropped = burst - subscriberQueueSize - 1
	assert.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return last.Total >= dropped-1 && last.Topic != ""
	}, 10*time.Second, 10*time.Millisecond)
	release()
}
