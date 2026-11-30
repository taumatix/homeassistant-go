package mqtt

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

func TestSecondConnectReturnsErrAlreadyConnected(t *testing.T) {
	broker := mqtttest.New(t)
	c := connectClient(t, broker, V5, "ha-double-connect")

	err := c.Connect(context.Background(), nil)

	assert.ErrorIs(t, err, ErrAlreadyConnected)
	require.NoError(t, c.Publish(context.Background(), "x/y", []byte("still up"), 0, false),
		"the refused second Connect must not disturb the first")
}

func TestConnectBoundsTheDialAndLeavesNothingRegistered(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			// A port nothing listens on: the dial can only be ended by ctx.
			c := NewClient(WithBroker(deadURL(t)), WithProtocolVersion(version))
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()

			start := time.Now()
			err := c.Connect(ctx, nil)

			require.Error(t, err)
			assert.Less(t, time.Since(start), 5*time.Second)
			assert.Nil(t, c.streaming.Load(), "a failed Connect must not leave a manager registered")
			assert.NotErrorIs(t, c.Connect(ctx, nil), ErrAlreadyConnected)
			assert.Error(t, c.Publish(context.Background(), "x", nil, 0, false))
		})
	}
}

// deadURL returns a broker URL whose port is closed again by the time it is used.
func deadURL(t *testing.T) string {
	t.Helper()
	b := mqtttest.New(t)
	url := b.URL()
	b.Stop()
	return url
}

func TestCloseIsBoundedByItsContextAndStillReleasesTheConnection(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			c := connectClient(t, broker, version, "ha-close-bound-"+protocolName(version))
			done := c.Done()
			expired, cancel := context.WithCancel(context.Background())
			cancel()

			start := time.Now()
			err := c.Close(expired)

			assert.Less(t, time.Since(start), 5*time.Second)
			assert.Error(t, err, "an unmet deadline is a real error, not nil")
			select {
			case <-done:
			default:
				t.Error("an expired Close must still release the connection")
			}
			assert.Nil(t, c.streaming.Load())
			assert.NoError(t, c.Close(context.Background()), "closing twice is harmless")
		})
	}
}
