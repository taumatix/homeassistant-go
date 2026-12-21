package api

import (
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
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

// A connection that drops right after a subscription was restored on it must be reported too. The
// callback below cuts the connection the moment the first change arrives on it, which is before the
// client has recorded which connection the subscription now lives on.
func TestADropRightAfterResubscribingIsReported(t *testing.T) {
	const cuts = 40
	server := fakeHAWebSocketWith(t, "secret", map[string]any{})
	defer server.Close()
	proxy := newCutProxy(t, server.URL)
	var reports atomic.Int64
	client := NewClient(WithBaseURL(proxy.url()), WithAuthToken("secret"),
		WithOnError(func(error) { reports.Add(1) }))
	defer func() { _ = client.Close() }()
	handle := entity.NewHandle[noAttributes](client, &entity.Description{Domain: "switch"}, "fake")

	var events atomic.Int64
	done := make(chan struct{})
	_, err := handle.Subscribe(t.Context(), func(_, _ *entity.State[noAttributes]) {
		n := events.Add(1)
		if n <= cuts {
			proxy.cut()
		} else if n == cuts+1 {
			close(done)
		}
	})
	require.NoError(t, err)
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatalf("only %d of %d changes arrived", events.Load(), cuts+1)
	}
	assert.Eventually(t, func() bool { return reports.Load() >= cuts }, 5*time.Second, 20*time.Millisecond,
		"%d connection drops, %d reported", cuts, reports.Load())
	time.Sleep(300 * time.Millisecond)
	assert.Equal(t, int64(cuts), reports.Load(), "each drop is reported once")
}

// Whichever of "the connection ended" and "the subscription was recorded on it" comes second reports
// the gap, and the pair reports it once. The order that used to lose the report is the first one: the
// connection ends while the restore loop is between subscribing on it and recording that.
func TestTheGapIsReportedInEitherOrder(t *testing.T) {
	ended := func() *WSConn {
		ws := &WSConn{done: make(chan struct{})}
		close(ws.done)
		return ws
	}
	setup := func(t *testing.T) (*Client, *entityWatch, chan error) {
		reports := make(chan error, 4)
		c := &Client{onError: func(err error) { reports <- err }}
		w := &entityWatch{conn: ended()}
		c.watches = map[*entityWatch]struct{}{w: {}}
		return c, w, reports
	}
	count := func(reports chan error) int {
		time.Sleep(200 * time.Millisecond)
		return len(reports)
	}

	t.Run("the connection ends before the subscription is recorded on it", func(t *testing.T) {
		c, w, reports := setup(t)
		ws := ended()
		c.connectionEnded(ws) // finds nothing recorded on ws yet
		assert.Zero(t, count(reports))
		c.adopt(w, ws, nil)
		select {
		case err := <-reports:
			assert.ErrorContains(t, err, "changes in between are not delivered")
		case <-time.After(5 * time.Second):
			t.Fatal("the gap was not reported")
		}
		assert.Zero(t, count(reports), "reported once")
	})

	t.Run("the subscription is recorded before the connection ends", func(t *testing.T) {
		c, w, reports := setup(t)
		ws := ended()
		c.adopt(w, ws, nil)
		assert.Zero(t, count(reports))
		c.connectionEnded(ws)
		select {
		case err := <-reports:
			assert.ErrorContains(t, err, "changes in between are not delivered")
		case <-time.After(5 * time.Second):
			t.Fatal("the gap was not reported")
		}
		assert.Zero(t, count(reports), "reported once")
	})
}

// The first connection has the same two orders as a restored one: it can end before Subscribe has
// recorded the subscription on it (the first change can cut it at once), and then connectionEnded
// finds nothing on it. Whichever comes second reports, and the pair reports once.
func TestTheFirstConnectionsGapIsReportedInEitherOrder(t *testing.T) {
	ended := func() *WSConn {
		ws := &WSConn{done: make(chan struct{})}
		close(ws.done)
		return ws
	}
	count := func(reports chan error) int {
		time.Sleep(200 * time.Millisecond)
		return len(reports)
	}
	setup := func() (*Client, *entityWatch, chan error) {
		reports := make(chan error, 4)
		return &Client{onError: func(err error) { reports <- err }}, &entityWatch{}, reports
	}

	t.Run("the connection ends before Subscribe records the subscription", func(t *testing.T) {
		c, w, reports := setup()
		ws := ended()
		w.conn = ws
		c.connectionEnded(ws) // finds no subscription on ws yet
		assert.Zero(t, count(reports))
		c.register(w, ws)
		select {
		case err := <-reports:
			assert.ErrorContains(t, err, "changes in between are not delivered")
		case <-time.After(5 * time.Second):
			t.Fatal("the gap was not reported")
		}
		assert.Zero(t, count(reports), "reported once")
	})

	t.Run("Subscribe records the subscription before the connection ends", func(t *testing.T) {
		c, w, reports := setup()
		ws := ended()
		w.conn = ws
		c.register(w, ws)
		assert.Zero(t, count(reports))
		c.connectionEnded(ws)
		select {
		case err := <-reports:
			assert.ErrorContains(t, err, "changes in between are not delivered")
		case <-time.After(5 * time.Second):
			t.Fatal("the gap was not reported")
		}
		assert.Zero(t, count(reports), "reported once")
	})
}
