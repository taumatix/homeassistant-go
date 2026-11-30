package mqtt

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

func TestSubscribeIsBoundedByTheSubscribeTimeout(t *testing.T) {
	// With a broker that never sends the SUBACK, Subscribe used to wait for
	// as long as the caller's context did -- forever for context.Background().
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			c := connectClient(t, broker, version, "ha-sub-timeout-"+protocolName(version),
				WithSubscribeTimeout(300*time.Millisecond))
			broker.StallSubscribe(t)

			start := time.Now()
			sub, err := c.Subscribe(context.Background(), "slow/topic", func(Message) error { return nil })

			require.Error(t, err)
			assert.Nil(t, sub)
			assert.Less(t, time.Since(start), 5*time.Second)
			assert.True(t, errors.Is(err, context.DeadlineExceeded), "got %v", err)
			var failed *SubscribeError
			require.ErrorAs(t, err, &failed)
			assert.Equal(t, []string{"slow/topic"}, failed.Topics)
			assert.Empty(t, c.snapshotSubscriptions(), "a timed-out subscription must not stay registered")
		})
	}
}

func TestSubscribeTimeoutIsALiveSetting(t *testing.T) {
	broker := mqtttest.New(t)
	c := connectClient(t, broker, V5, "ha-sub-timeout-live")
	broker.StallSubscribe(t)

	c.SetSubscribeTimeout(200 * time.Millisecond)
	start := time.Now()
	_, err := c.Subscribe(context.Background(), "slow/topic", func(Message) error { return nil })

	require.Error(t, err)
	assert.Less(t, time.Since(start), 5*time.Second)
}

// recordingConn is a brokerConn that records subscribe calls and fails the
// first n of them.
type recordingConn struct {
	mu        sync.Mutex
	failFirst int
	calls     [][]string
}

func (r *recordingConn) connect(context.Context, context.Context) error { return nil }
func (r *recordingConn) publish(context.Context, string, []byte, byte, bool) error {
	return nil
}
func (r *recordingConn) unsubscribe(context.Context, []string) error { return nil }
func (r *recordingConn) disconnect(context.Context) error            { return nil }
func (r *recordingConn) subscribe(_ context.Context, topics []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, append([]string(nil), topics...))
	if len(r.calls) <= r.failFirst {
		return errors.New("suback lost")
	}
	return nil
}

func TestSubscribeAfterAFailureResendsEveryFilter(t *testing.T) {
	c := NewClient()
	conn := &recordingConn{}
	manager := &streamingManager{log: slog.New(slog.DiscardHandler), conn: conn, subscriptions: registry{}}
	c.streaming.Store(manager)
	ctx := context.Background()
	noop := func(Message) error { return nil }

	_, err := c.Subscribe(ctx, "a", noop)
	require.NoError(t, err)
	conn.mu.Lock()
	conn.failFirst = 2 // the next attempt (call 2) fails
	conn.mu.Unlock()
	_, err = c.Subscribe(ctx, "b", noop)
	require.Error(t, err)
	_, err = c.Subscribe(ctx, "c", noop)
	require.NoError(t, err)
	_, err = c.Subscribe(ctx, "d", noop)
	require.NoError(t, err)

	conn.mu.Lock()
	defer conn.mu.Unlock()
	assert.Equal(t, [][]string{{"a"}, {"b"}, {"a", "c"}, {"d"}}, conn.calls,
		"only new filters normally; every filter once, after a failure")
}
