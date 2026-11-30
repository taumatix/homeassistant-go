//go:build integration

package api

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	hatest "github.com/taumatix/homeassistant-go/internal/test"
)

func TestWebSocket(t *testing.T) {
	h := hatest.Start(t)
	client := NewClient(WithAuthToken(h.Token), WithBaseURL(h.BaseURL))

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	conn, err := client.ConnectWebSocket(ctx)
	require.NoError(t, err)
	defer conn.Close()
	require.NotEmpty(t, conn.HAVersion())
	require.NoError(t, conn.Ping(ctx))

	t.Run("GetStates", func(t *testing.T) {
		states, err := conn.GetStates(ctx)
		require.NoError(t, err)
		present := map[string]string{}
		for _, state := range states {
			present[state.EntityID] = state.State
		}
		require.Contains(t, present, "switch.test_switch")
	})

	t.Run("StateChangedEvents", func(t *testing.T) {
		events := make(chan StateChangedEventData, 16)
		subscription, err := conn.SubscribeEvents(ctx, "state_changed", func(event WSEvent) {
			if changed, err := event.StateChanged(); err == nil {
				events <- *changed
			}
		})
		require.NoError(t, err)
		defer conn.UnsubscribeEvents(ctx, subscription)

		_, err = client.CallService(context.Background(), "input_boolean", "turn_on", map[string]any{
			"entity_id": "input_boolean.switch_state",
		})
		require.NoError(t, err)
		defer client.CallService(context.Background(), "input_boolean", "turn_off", map[string]any{
			"entity_id": "input_boolean.switch_state",
		})

		deadline := time.After(30 * time.Second)
		for {
			select {
			case changed := <-events:
				if changed.EntityID != "input_boolean.switch_state" {
					continue
				}
				require.NotNil(t, changed.NewState)
				assert.Equal(t, "on", changed.NewState.State)
				return
			case <-deadline:
				t.Fatal("timed out waiting for the state_changed event")
			}
		}
	})

	t.Run("CallService", func(t *testing.T) {
		_, err := conn.CallService(ctx, "light", "turn_on", map[string]any{"brightness": 128}, &WSTarget{
			EntityID: []string{"light.test_light"},
		})
		require.NoError(t, err)

		require.Eventually(t, func() bool {
			state, err := client.GetState(context.Background(), "light.test_light")
			return err == nil && state.State == "on"
		}, 15*time.Second, 200*time.Millisecond)

		_, err = conn.CallService(ctx, "light", "turn_off", nil, &WSTarget{
			EntityID: []string{"light.test_light"},
		})
		require.NoError(t, err)
	})
}
