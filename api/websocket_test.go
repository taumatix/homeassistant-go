package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeHAWebSocket implements the Home Assistant WebSocket handshake and a
// minimal command set for unit tests.
func fakeHAWebSocket(t *testing.T, validToken string) *httptest.Server {
	t.Helper()
	return fakeHAWebSocketWith(t, validToken, map[string]any{})
}

// fakeHAWebSocketWith is fakeHAWebSocket with the attributes of the state its
// state_changed event carries.
func fakeHAWebSocketWith(t *testing.T, validToken string, eventAttributes map[string]any) *httptest.Server {
	t.Helper()
	upgrader := websocket.Upgrader{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websocket" {
			http.NotFound(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		require.NoError(t, err)
		defer func() { assert.NoError(t, conn.Close()) }()

		require.NoError(t, conn.WriteJSON(map[string]any{"type": "auth_required", "ha_version": "2025.12.0"}))
		auth := map[string]any{}
		require.NoError(t, conn.ReadJSON(&auth))
		require.Equal(t, "auth", auth["type"])
		if auth["access_token"] != validToken {
			require.NoError(t, conn.WriteJSON(map[string]any{"type": "auth_invalid", "message": "Invalid access token"}))
			return
		}
		require.NoError(t, conn.WriteJSON(map[string]any{"type": "auth_ok", "ha_version": "2025.12.0"}))

		for {
			message := map[string]any{}
			if err := conn.ReadJSON(&message); err != nil {
				return
			}
			id := message["id"]
			switch message["type"] {
			case "ping":
				require.NoError(t, conn.WriteJSON(map[string]any{"id": id, "type": "pong"}))
			case "get_states":
				require.NoError(t, conn.WriteJSON(map[string]any{
					"id": id, "type": "result", "success": true,
					"result": []map[string]any{{
						"entity_id": "switch.fake", "state": "on",
						"attributes":   map[string]any{},
						"last_changed": "2026-07-19T00:00:00+00:00", "last_reported": "2026-07-19T00:00:00+00:00", "last_updated": "2026-07-19T00:00:00+00:00",
						"context": map[string]any{"id": "01ABC", "parent_id": nil, "user_id": nil},
					}},
				}))
			case "subscribe_events":
				require.NoError(t, conn.WriteJSON(map[string]any{"id": id, "type": "result", "success": true, "result": nil}))
				// deliver one event right after the result
				require.NoError(t, conn.WriteJSON(map[string]any{
					"id": id, "type": "event",
					"event": map[string]any{
						"event_type": "state_changed",
						"data": map[string]any{
							"entity_id": "switch.fake",
							"new_state": map[string]any{
								"entity_id": "switch.fake", "state": "off",
								"attributes":   eventAttributes,
								"last_changed": "2026-07-19T00:00:01+00:00", "last_reported": "2026-07-19T00:00:01+00:00", "last_updated": "2026-07-19T00:00:01+00:00",
								"context": map[string]any{"id": "01ABD", "parent_id": nil, "user_id": nil},
							},
						},
						"origin": "LOCAL", "time_fired": "2026-07-19T00:00:01+00:00",
						"context": map[string]any{"id": "01ABD", "parent_id": nil, "user_id": nil},
					},
				}))
			case "unsubscribe_events":
				require.NoError(t, conn.WriteJSON(map[string]any{"id": id, "type": "result", "success": true, "result": nil}))
			case "call_service":
				if message["domain"] == "broken" {
					require.NoError(t, conn.WriteJSON(map[string]any{
						"id": id, "type": "result", "success": false,
						"error": map[string]any{"code": "not_found", "message": "Service not found"},
					}))
					continue
				}
				require.NoError(t, conn.WriteJSON(map[string]any{
					"id": id, "type": "result", "success": true,
					"result": map[string]any{"context": map[string]any{"id": "01ABE"}},
				}))
			}
		}
	}))
}

func wsTestClient(t *testing.T, server *httptest.Server, token string) *Client {
	t.Helper()
	return NewClient(WithBaseURL(server.URL), WithAuthToken(token))
}

func TestWebSocketAuth(t *testing.T) {
	server := fakeHAWebSocket(t, "secret")
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := wsTestClient(t, server, "secret").ConnectWebSocket(ctx)
	require.NoError(t, err)
	assert.Equal(t, "2025.12.0", conn.HAVersion())
	require.NoError(t, conn.Ping(ctx))
	require.NoError(t, conn.Close())

	_, err = wsTestClient(t, server, "wrong").ConnectWebSocket(ctx)
	require.ErrorContains(t, err, "auth_invalid")
}

func TestWebSocketGetStates(t *testing.T) {
	server := fakeHAWebSocket(t, "secret")
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := wsTestClient(t, server, "secret").ConnectWebSocket(ctx)
	require.NoError(t, err)
	defer func() { assert.NoError(t, conn.Close()) }()

	states, err := conn.GetStates(ctx)
	require.NoError(t, err)
	require.Len(t, states, 1)
	assert.Equal(t, "switch.fake", states[0].EntityID)
	assert.Equal(t, "on", states[0].State)
}

func TestWebSocketSubscribeEvents(t *testing.T) {
	server := fakeHAWebSocket(t, "secret")
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := wsTestClient(t, server, "secret").ConnectWebSocket(ctx)
	require.NoError(t, err)
	defer func() { assert.NoError(t, conn.Close()) }()

	events := make(chan WSEvent, 1)
	subscription, err := conn.SubscribeEvents(ctx, "state_changed", func(event WSEvent) {
		select {
		case events <- event:
		default:
		}
	})
	require.NoError(t, err)

	select {
	case event := <-events:
		require.Equal(t, "state_changed", event.EventType)
		changed, err := event.StateChanged()
		require.NoError(t, err)
		assert.Equal(t, "switch.fake", changed.EntityID)
		require.NotNil(t, changed.NewState)
		assert.Equal(t, "off", changed.NewState.State)
	case <-ctx.Done():
		t.Fatal("timed out waiting for the event")
	}

	require.NoError(t, conn.UnsubscribeEvents(ctx, subscription))
}

func TestWebSocketCallService(t *testing.T) {
	server := fakeHAWebSocket(t, "secret")
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := wsTestClient(t, server, "secret").ConnectWebSocket(ctx)
	require.NoError(t, err)
	defer func() { assert.NoError(t, conn.Close()) }()

	result, err := conn.CallService(ctx, "switch", "turn_on", nil, &WSTarget{EntityID: []string{"switch.fake"}})
	require.NoError(t, err)
	decoded := map[string]any{}
	require.NoError(t, json.Unmarshal(result, &decoded))
	assert.Contains(t, decoded, "context")

	_, err = conn.CallService(ctx, "broken", "turn_on", nil, nil)
	wsErr := &WSError{}
	require.ErrorAs(t, err, &wsErr)
	assert.Equal(t, "not_found", wsErr.Code)
}
