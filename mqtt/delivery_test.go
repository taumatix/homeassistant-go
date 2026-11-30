package mqtt

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

func TestSlowCallbackDoesNotBlockAnotherSubscription(t *testing.T) {
	// Callbacks used to run inside the broker library's receive path, which
	// waited for all of them: one stuck handler stopped every subscription.
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			c := connectClient(t, broker, version, "ha-slow-sub-"+protocolName(version))
			release := make(chan struct{})
			var once sync.Once
			t.Cleanup(func() { once.Do(func() { close(release) }) })
			entered := make(chan struct{}, 1)
			fast := make(chan Message, 4)

			_, err := c.Subscribe(context.Background(), "slow/topic", func(Message) error {
				select {
				case entered <- struct{}{}:
				default:
				}
				<-release
				return nil
			})
			require.NoError(t, err)
			_, err = c.Subscribe(context.Background(), "fast/topic", func(m Message) error {
				fast <- m
				return nil
			})
			require.NoError(t, err)
			publisher := connectClient(t, broker, V5, "ha-slow-sub-publisher-"+protocolName(version))

			require.NoError(t, publisher.Publish(context.Background(), "slow/topic", []byte("stuck"), 1, false))
			<-entered
			require.NoError(t, publisher.Publish(context.Background(), "fast/topic", []byte("through"), 1, false))

			assert.Equal(t, "through", string(awaitMessage(t, fast, "the fast subscription while another callback is stuck").Payload))
			once.Do(func() { close(release) })
		})
	}
}

func TestDeliveryKeepsOrderPerSubscription(t *testing.T) {
	broker := mqtttest.New(t)
	c := connectClient(t, broker, V5, "ha-order")
	var mu sync.Mutex
	var got []string
	done := make(chan struct{})
	const n = 100
	_, err := c.Subscribe(context.Background(), "order/topic", func(m Message) error {
		mu.Lock()
		got = append(got, string(m.Payload))
		last := len(got) == n
		mu.Unlock()
		if last {
			close(done)
		}
		return nil
	})
	require.NoError(t, err)
	publisher := connectClient(t, broker, V5, "ha-order-publisher")

	var want []string
	for i := 0; i < n; i++ {
		want = append(want, fmt.Sprint(i))
		require.NoError(t, publisher.Publish(context.Background(), "order/topic", []byte(fmt.Sprint(i)), 1, false))
	}

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("not every message was delivered")
	}
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, want, got)
}

func TestFullQueueDropsTheOldestAndKeepsTheNewest(t *testing.T) {
	// Documented overflow policy: a subscription whose callback cannot keep up
	// keeps its newest subscriberQueueSize messages and drops the oldest.
	s := &subscriber{cb: func(Message) error { return nil }}
	block := make(chan struct{})
	started := make(chan struct{})
	var mu sync.Mutex
	var got []string
	s.cb = func(m Message) error {
		select {
		case <-started:
		default:
			close(started)
		}
		<-block
		mu.Lock()
		got = append(got, string(m.Payload))
		mu.Unlock()
		return nil
	}
	log := slog.New(slog.DiscardHandler)

	s.enqueue(Message{Payload: []byte("first")}, log)
	<-started // the worker holds "first"; the queue is empty and fills from here
	total := subscriberQueueSize + 50
	for i := 0; i < total; i++ {
		s.enqueue(Message{Payload: []byte(fmt.Sprint(i))}, log)
	}
	close(block)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 1+subscriberQueueSize
	}, 5*time.Second, 5*time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, "first", got[0])
	assert.Equal(t, fmt.Sprint(50), got[1], "the 50 oldest queued messages were dropped")
	assert.Equal(t, fmt.Sprint(total-1), got[len(got)-1], "the newest survives")
}

func TestDeviceSubscriptionsAreSafeConcurrently(t *testing.T) {
	// Close racing Announce: both touch Device.subscriptions.
	c := NewClient()
	d := &Device{c: c}
	route := commandTopics([]CommandRoute{{Topic: "race/topic", Handle: func(context.Context, string) error { return nil }}})[0]
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = d.serve(context.Background(), route)
		}()
		go func() {
			defer wg.Done()
			_ = d.unsubscribe(context.Background())
		}()
	}
	wg.Wait()
	_ = d.unsubscribe(context.Background())
	assert.Empty(t, c.snapshotSubscriptions())
}
