//go:build integration

package ha_test

import (
	"context"
	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/mqtt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	hatest "github.com/taumatix/homeassistant-go/internal/test"
)

func TestMain(m *testing.M) {
	code := m.Run()
	hatest.Stop()
	os.Exit(code)
}

func TestHarnessSmoke(t *testing.T) {
	h := hatest.Start(t)

	c := api.NewClient(api.WithAuthToken(h.Token), api.WithBaseURL(h.BaseURL))

	status, err := c.GetAPIStatus(context.Background())
	require.NoError(t, err)
	require.Equal(t, "API running.", status.Message)

	states, err := c.GetStates(context.Background())
	require.NoError(t, err)
	present := map[string]bool{}
	for _, s := range states {
		present[s.EntityID] = true
	}
	for _, want := range []string{
		"sensor.test_temperature",
		"binary_sensor.test_motion",
		"light.test_light",
		"switch.test_switch",
		"cover.test_cover",
		"climate.test_thermostat",
	} {
		assert.True(t, present[want], "entity %s should exist", want)
	}

	// Raw MQTT round trip against the broker: subscribe and receive our own
	// publication.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	mc := mqtt.NewClient(mqtt.WithBroker(h.BrokerURL))
	require.NoError(t, mc.Connect(ctx, nil))
	defer mc.Close(context.Background())

	received := make(chan mqtt.Message, 1)
	sub, err := mc.Subscribe(ctx, "ha-test/smoke", func(message mqtt.Message) error {
		select {
		case received <- message:
		default:
		}
		return nil
	})
	require.NoError(t, err)
	defer mc.Unsubscribe(ctx, sub)

	require.NoError(t, mc.Publish(ctx, "ha-test/smoke", []byte("hello"), 1, false))

	select {
	case message := <-received:
		require.Equal(t, "hello", string(message.Payload))
		require.Equal(t, "ha-test/smoke", message.Topic)
	case <-ctx.Done():
		t.Fatal("timed out waiting for the MQTT echo")
	}
}

// TestMQTTStreamShutdown verifies that StopEventStream releases every
// goroutine the event stream spawned.
func TestMQTTStreamShutdown(t *testing.T) {
	h := hatest.Start(t)
	before := goleak.IgnoreCurrent()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	c := mqtt.NewClient(mqtt.WithBroker(h.BrokerURL))
	require.NoError(t, c.Connect(ctx, nil))
	_, err := c.Subscribe(ctx, "ha-test/shutdown", func(message mqtt.Message) error { return nil })
	require.NoError(t, err)
	require.NoError(t, c.Publish(ctx, "ha-test/shutdown", []byte("ping"), 1, false))
	require.NoError(t, c.Close(ctx))

	goleak.VerifyNone(t, before)
}
