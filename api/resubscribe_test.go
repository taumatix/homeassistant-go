package api

import (
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/entity"
)

// cutProxy forwards TCP to a server and can cut every open connection, as a
// network drop or a Home Assistant restart does.
type cutProxy struct {
	ln       net.Listener
	mu       sync.Mutex
	conns    []net.Conn
	accepted int
}

func newCutProxy(t *testing.T, serverURL string) *cutProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	p := &cutProxy{ln: ln}
	go func() {
		for {
			down, err := ln.Accept()
			if err != nil {
				return
			}
			up, err := net.Dial("tcp", strings.TrimPrefix(serverURL, "http://"))
			if err != nil {
				_ = down.Close()
				continue
			}
			p.mu.Lock()
			p.accepted++
			p.conns = append(p.conns, down, up)
			p.mu.Unlock()
			go func() { _, _ = io.Copy(up, down); _ = up.Close() }()
			go func() { _, _ = io.Copy(down, up); _ = down.Close() }()
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); p.cut() })
	return p
}

func (p *cutProxy) url() string { return "http://" + p.ln.Addr().String() }

func (p *cutProxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		_ = c.Close()
	}
	p.conns = nil
}

func (p *cutProxy) connections() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.accepted
}

type noAttributes = struct{}

func TestASubscriptionSurvivesADroppedConnection(t *testing.T) {
	server := fakeHAWebSocketWith(t, "secret", map[string]any{})
	defer server.Close()
	proxy := newCutProxy(t, server.URL)
	reported := make(chan error, 8)
	client := NewClient(WithBaseURL(proxy.url()), WithAuthToken("secret"),
		WithOnError(func(err error) { reported <- err }))
	defer func() { _ = client.Close() }()
	handle := entity.NewHandle[noAttributes](client, &entity.Description{Domain: "switch"}, "fake")

	// The fake server sends one change after each subscribe_events.
	changes := make(chan struct{}, 8)
	unsubscribe, err := handle.Subscribe(t.Context(), func(_, _ *entity.State[noAttributes]) { changes <- struct{}{} })
	require.NoError(t, err)
	received := func(what string) {
		t.Helper()
		select {
		case <-changes:
		case <-time.After(10 * time.Second):
			t.Fatal(what)
		}
	}
	received("no change on the first connection")

	for range 2 {
		proxy.cut()
		received("the subscription went silent after the connection dropped")
		select {
		case err := <-reported:
			assert.ErrorContains(t, err, "changes in between are not delivered")
		case <-time.After(10 * time.Second):
			t.Fatal("the gap was not reported")
		}
	}

	// Once nothing is subscribed, a drop is not followed by a new connection.
	require.NoError(t, unsubscribe(t.Context()))
	before := proxy.connections()
	proxy.cut()
	time.Sleep(1500 * time.Millisecond)
	assert.Equal(t, before, proxy.connections())
}

func TestCloseEndsASubscriptionForGood(t *testing.T) {
	server := fakeHAWebSocketWith(t, "secret", map[string]any{})
	defer server.Close()
	proxy := newCutProxy(t, server.URL)
	client := NewClient(WithBaseURL(proxy.url()), WithAuthToken("secret"),
		WithOnError(func(err error) { t.Errorf("reported after Close: %v", err) }))
	handle := entity.NewHandle[noAttributes](client, &entity.Description{Domain: "switch"}, "fake")
	unsubscribe, err := handle.Subscribe(t.Context(), func(_, _ *entity.State[noAttributes]) {})
	require.NoError(t, err)

	require.NoError(t, client.Close())
	time.Sleep(1500 * time.Millisecond)
	assert.Equal(t, 1, proxy.connections())
	assert.NoError(t, unsubscribe(t.Context()))
}
