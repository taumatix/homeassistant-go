package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// silentHAWebSocket completes the handshake and then reads and ignores everything: a connection
// the network has dropped without closing, as a NAT timeout leaves it. pings counts what it was
// sent.
func silentHAWebSocket(t *testing.T, pings *atomic.Int32) *httptest.Server {
	t.Helper()
	upgrader := websocket.Upgrader{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.WriteJSON(map[string]any{"type": "auth_required", "ha_version": "2025.12.0"})
		auth := map[string]any{}
		if conn.ReadJSON(&auth) != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"type": "auth_ok", "ha_version": "2025.12.0"})
		for {
			message := map[string]any{}
			if conn.ReadJSON(&message) != nil {
				return
			}
			if message["type"] == "ping" {
				pings.Add(1)
			}
		}
	}))
}

func TestAConnectionThatStopsAnsweringIsClosed(t *testing.T) {
	var pings atomic.Int32
	server := silentHAWebSocket(t, &pings)
	defer server.Close()
	client := NewClient(WithBaseURL(server.URL), WithAuthToken("x"), WithWebSocketKeepAlive(30*time.Millisecond, 50*time.Millisecond))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := client.ConnectWebSocket(ctx)
	require.NoError(t, err)

	select {
	case <-conn.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("a connection that answers nothing was never closed")
	}
	assert.Positive(t, pings.Load(), "it was pinged")
}

func TestAConnectionThatAnswersIsKept(t *testing.T) {
	server := fakeHAWebSocket(t, "secret")
	defer server.Close()
	client := NewClient(WithBaseURL(server.URL), WithAuthToken("secret"), WithWebSocketKeepAlive(20*time.Millisecond, 500*time.Millisecond))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := client.ConnectWebSocket(ctx)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	select {
	case <-conn.Done():
		t.Fatal("a healthy connection was closed")
	case <-time.After(400 * time.Millisecond):
	}
	require.NoError(t, conn.Ping(ctx))
}

func TestKeepAliveCanBeTurnedOff(t *testing.T) {
	var pings atomic.Int32
	server := silentHAWebSocket(t, &pings)
	defer server.Close()
	client := NewClient(WithBaseURL(server.URL), WithAuthToken("x"), WithWebSocketKeepAlive(0, 0))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := client.ConnectWebSocket(ctx)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	select {
	case <-conn.Done():
		t.Fatal("closed with keep-alive off")
	case <-time.After(300 * time.Millisecond):
	}
	assert.Zero(t, pings.Load())
}
