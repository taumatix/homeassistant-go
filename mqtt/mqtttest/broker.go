// Package mqtttest provides an in-process MQTT broker for testing code that uses
// homeassistant-go/mqtt, both this module's own tests and yours.
//
// # Testing your own code
//
// To fake Home Assistant above the wire, implement entity.Transport, which
// every domain package accepts. To see what Home Assistant would see, fake the
// broker: start a Broker, point a real mqtt.Client at Broker.URL, and assert on
// what reached the broker.
//
//	broker := mqtttest.New(t)
//	client := mqtt.NewClient(mqtt.WithBroker(broker.URL()))
//	// ... Connect, serve devices, call Report* ...
//	broker.AwaitPayload(t, "homeassistant-go/switch/lamp/state", "ON")
//	payload, retained := broker.Retained("homeassistant/switch/lamp/config")
//
// Broker.Publish plays Home Assistant (or a button press) toward your code. For
// the REST side see package apitest. This path is wire-level, so a test sees what
// Home Assistant would.
//
// # Why a real broker
//

// Dual-protocol support cannot be proven by round-tripping homeassistant-go's client
// through itself: a v5 client and a v3.1.1 client agreeing with their own
// encoder proves nothing about what actually reached the wire. mochi-mqtt is
// a real, independent broker implementation, so what it observed -- the
// CONNECT packet's protocol version byte, a retained message replayed to a
// late subscriber, a Last Will fired on an unclean drop -- is evidence about
// the wire, not about homeassistant-go agreeing with itself. It starts in milliseconds
// and needs nothing installed, which is what makes that evidence available
// under `go test` instead of only under `make integration`.
package mqtttest

import (
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	mqttbroker "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"
	"github.com/stretchr/testify/require"
)

// Broker is an MQTT broker recording everything published to it, and every
// client's own CONNECT packet.
type Broker struct {
	server    *mqttbroker.Server
	stopOnce  sync.Once
	addr      string
	tlsConfig *tls.Config

	mu          sync.Mutex
	credentials *[2]string
	published   map[string]string
	retained    map[string]string
	connections map[string]connectionInfo
	denied      map[string]bool
	deniedCode  map[string]byte
	stall       chan struct{}
}

type connectionInfo struct {
	protocolVersion byte
	conn            net.Conn
	username        string
	peerCertificate *x509.Certificate
}

// New starts a broker on a free port and stops it when the test ends.
func New(t testing.TB) *Broker {
	t.Helper()
	return start(t, nil)
}

// NewTLS starts a broker that accepts only TLS connections, configured by
// cfg, and stops it when the test ends. Its URL uses the mqtts scheme. For
// mutual TLS, set cfg.ClientAuth to tls.RequireAndVerifyClientCert and
// cfg.ClientCAs to the authority that signs client certificates; then
// PeerCertificate tells which one a client presented.
func NewTLS(t testing.TB, cfg *tls.Config) *Broker {
	t.Helper()
	require.NotNil(t, cfg, "NewTLS needs a TLS configuration with a server certificate")
	return start(t, cfg)
}

func start(t testing.TB, tlsConfig *tls.Config) *Broker {
	t.Helper()

	b := &Broker{
		tlsConfig: tlsConfig,
		server: mqttbroker.New(&mqttbroker.Options{
			InlineClient: true,
			// mochi logs to stdout by default, which would spill into a consumer's test output.
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		}),
		addr:        fmt.Sprintf("localhost:%d", freePort(t)),
		published:   map[string]string{},
		retained:    map[string]string{},
		connections: map[string]connectionInfo{},
		denied:      map[string]bool{},
		deniedCode:  map[string]byte{},
	}

	require.NoError(t, b.server.AddHook(&connectHook{b: b}, nil))
	require.NoError(t, b.server.AddListener(
		newTrackedListener("mqtttest", b.addr, tlsConfig),
	))

	go func() { _ = b.server.Serve() }()
	t.Cleanup(b.Stop)

	// The inline client is mochi's own hook for observing traffic, which is how
	// a test sees what was published without pretending to be Home Assistant.
	require.NoError(t, b.server.Subscribe("#", 1, func(_ *mqttbroker.Client, _ packets.Subscription, pk packets.Packet) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.published[pk.TopicName] = string(pk.Payload)
	}))

	waitForListener(t, b.addr)
	return b
}

// Stop shuts the broker down early, leaving its URL pointing at a closed port.
func (b *Broker) Stop() { b.stopOnce.Do(func() { _ = b.server.Close() }) }

// URL is the broker's address in the form homeassistant-go's client expects:
// tcp://, or mqtts:// for a broker started by NewTLS.
func (b *Broker) URL() string {
	if b.tlsConfig != nil {
		return "mqtts://" + b.addr
	}
	return "tcp://" + b.addr
}

// RequireCredentials makes the broker refuse every later CONNECT that does
// not carry exactly this user name and password, with the CONNACK code for
// bad credentials (0x86 on v5, 0x04 on v3.1.1). Without it, the broker admits
// everyone.
func (b *Broker) RequireCredentials(username, password string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.credentials = &[2]string{username, password}
}

// Username returns the user name the named client's CONNECT carried, empty
// when it sent none, waiting for the connection if it has not landed yet.
func (b *Broker) Username(t testing.TB, clientID string) string {
	t.Helper()
	return b.awaitConnection(t, clientID).username
}

// PeerCertificate returns the certificate the named client presented during
// the TLS handshake, nil when it presented none or the broker is not TLS,
// waiting for the connection if it has not landed yet.
func (b *Broker) PeerCertificate(t testing.TB, clientID string) *x509.Certificate {
	t.Helper()
	return b.awaitConnection(t, clientID).peerCertificate
}

// ReceivedConnect reports, without waiting, whether a CONNECT from the named
// client has reached the broker, whether or not the broker then accepted it.
func (b *Broker) ReceivedConnect(clientID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.connections[clientID]
	return ok
}

func (b *Broker) awaitConnection(t testing.TB, clientID string) connectionInfo {
	t.Helper()
	var info connectionInfo
	require.Eventually(t, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		var ok bool
		info, ok = b.connections[clientID]
		return ok
	}, 10*time.Second, 5*time.Millisecond, "client %q never connected to the broker", clientID)
	return info
}

// ProtocolVersion returns the MQTT protocol level byte the named client's
// CONNECT packet carried -- 4 for 3.1.1, 5 for 5.0 -- waiting for the
// connection if it has not landed yet. This is what makes the load-bearing
// test assert the actual wire protocol rather than homeassistant-go's own bookkeeping.
func (b *Broker) ProtocolVersion(t testing.TB, clientID string) byte {
	t.Helper()
	return b.awaitConnection(t, clientID).protocolVersion
}

// DenySubscribe makes the broker refuse every later SUBSCRIBE for exactly
// this topic filter, the way an ACL that permits CONNECT but not SUBSCRIBE
// does: the client is connected and healthy, and the SUBACK says failure
// (0x87 on v5, 0x80 on v3.1.1). Publishing to the topic stays allowed.
func (b *Broker) DenySubscribe(filter string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.denied[filter] = true
}

// StallSubscribe makes the broker hold every later SUBSCRIBE without
// answering, the way an overloaded or partitioned broker does, until the
// returned release is called (or the test ends).
func (b *Broker) StallSubscribe(t testing.TB) (release func()) {
	t.Helper()
	gate := make(chan struct{})
	b.mu.Lock()
	b.stall = gate
	b.mu.Unlock()
	var once sync.Once
	release = func() { once.Do(func() { close(gate) }) }
	t.Cleanup(release)
	return release
}

// DenySubscribeWith is DenySubscribe with the SUBACK reason code of your
// choice for a v5 client, such as 0x8F (topic filter invalid), 0x97 (quota
// exceeded) or 0x80 (unspecified error). A v3.1.1 SUBACK has one failure
// value, so a v3.1.1 client always sees 0x80.
func (b *Broker) DenySubscribeWith(filter string, code byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.denied[filter] = true
	b.deniedCode[filter] = code
}

// AllowSubscribe lifts a DenySubscribe or DenySubscribeWith.
func (b *Broker) AllowSubscribe(filter string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.denied, filter)
	delete(b.deniedCode, filter)
}

// KillConnection closes a client's raw TCP connection without a DISCONNECT
// packet. This is the only way to make the broker deliver that client's Last
// Will: a clean shutdown through either paho client library always sends
// DISCONNECT first, and per MQTT-3.14.4-3 the broker clears the pending will
// as soon as it sees one, so calling homeassistant-go's own Close never exercises this
// path -- only a connection that drops without warning does.
func (b *Broker) KillConnection(t testing.TB, clientID string) {
	t.Helper()
	b.mu.Lock()
	info, ok := b.connections[clientID]
	b.mu.Unlock()
	require.True(t, ok, "client %q never connected to the broker", clientID)
	require.NoError(t, info.conn.Close())
}

// Publish publishes payload to topic from the broker itself, as Home Assistant
// would publish a command. It fails the test when the broker refuses.
func (b *Broker) Publish(t testing.TB, topic, payload string, retain bool) {
	t.Helper()
	// Server.Publish injects the packet without running OnPublish hooks.
	b.recordRetained(topic, []byte(payload), retain)
	require.NoError(t, b.server.Publish(topic, []byte(payload), retain, 1))
}

func (b *Broker) recordRetained(topic string, payload []byte, retain bool) {
	if !retain {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(payload) == 0 {
		delete(b.retained, topic)
		return
	}
	b.retained[topic] = string(payload)
}

// Published returns the last payload published to topic, and whether anything was.
// The broker records a publish just after acknowledging it, so a read right after
// the publisher returns can miss it: use AwaitPayload, or poll.
func (b *Broker) Published(topic string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	payload, ok := b.published[topic]
	return payload, ok
}

// Retained returns the payload the broker holds retained for topic, and whether
// there is one. A publish that was not retained leaves the earlier retained
// payload in place; an empty retained payload clears it, as MQTT specifies.
func (b *Broker) Retained(topic string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	payload, ok := b.retained[topic]
	return payload, ok
}

// Await waits for a topic to be published and returns its payload.
//
// Waiting rather than reading: publishing is asynchronous through the client
// libraries, so a test that read immediately would be racing the client's own
// send loop.
func (b *Broker) Await(t testing.TB, topic string) string {
	t.Helper()
	var payload string
	require.Eventually(t, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		value, ok := b.published[topic]
		payload = value
		return ok
	}, 10*time.Second, 5*time.Millisecond,
		"nothing was published to %q; the broker saw %v", topic, b.Topics())
	return payload
}

// AwaitPayload waits until the last payload published to topic equals want.
// Await returns the first value seen, which is the wrong question for a topic
// that changes ("online" then "offline").
func (b *Broker) AwaitPayload(t testing.TB, topic, want string) {
	t.Helper()
	var got string
	require.Eventually(t, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		got = b.published[topic]
		return got == want
	}, 10*time.Second, 5*time.Millisecond,
		"topic %q never became %q (last payload %q)", topic, want, got)
}

// Topics lists every topic published to, which is what a failing Await
// prints: the useful question when a topic is missing is almost always "then
// what did it publish instead?".
func (b *Broker) Topics() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	topics := make([]string, 0, len(b.published))
	for topic := range b.published {
		topics = append(topics, topic)
	}
	return topics
}

// connectHook records each client's CONNECT packet protocol version and raw
// connection as it lands, which is otherwise only visible inside mochi
// itself.
type connectHook struct {
	mqttbroker.HookBase
	b *Broker
}

func (h *connectHook) ID() string { return "mqtttest-connect" }

func (h *connectHook) Provides(b byte) bool {
	switch b {
	case mqttbroker.OnConnect, mqttbroker.OnConnectAuthenticate, mqttbroker.OnACLCheck, mqttbroker.OnSubscribe, mqttbroker.OnSubscribed, mqttbroker.OnPublish:
		return true
	}
	return false
}

// OnConnectAuthenticate admits everyone until RequireCredentials names the
// one user name and password to accept.
func (h *connectHook) OnConnectAuthenticate(_ *mqttbroker.Client, pk packets.Packet) bool {
	h.b.mu.Lock()
	defer h.b.mu.Unlock()
	want := h.b.credentials
	if want == nil {
		return true
	}
	return pk.Connect.UsernameFlag && pk.Connect.PasswordFlag &&
		subtle.ConstantTimeCompare(pk.Connect.Username, []byte(want[0])) == 1 &&
		subtle.ConstantTimeCompare(pk.Connect.Password, []byte(want[1])) == 1
}

// OnACLCheck allows everything except subscribing to a filter named by
// DenySubscribe. It replaces mochi's allow-all hook, because mochi grants
// access when any hook says yes, so a deny hook beside allow-all denies
// nothing.
func (h *connectHook) OnACLCheck(_ *mqttbroker.Client, topic string, write bool) bool {
	if write {
		return true
	}
	h.b.mu.Lock()
	defer h.b.mu.Unlock()
	return !h.b.denied[topic]
}

// OnPublish records the retain flag as the publisher sent it, which the inline
// subscriber cannot see (a broker clears it when delivering to subscribers).
func (h *connectHook) OnPublish(_ *mqttbroker.Client, pk packets.Packet) (packets.Packet, error) {
	h.b.recordRetained(pk.TopicName, pk.Payload, pk.FixedHeader.Retain)
	return pk, nil
}

// OnSubscribe parks the SUBSCRIBE while StallSubscribe is in force.
func (h *connectHook) OnSubscribe(_ *mqttbroker.Client, pk packets.Packet) packets.Packet {
	h.b.mu.Lock()
	gate := h.b.stall
	h.b.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return pk
}

// OnSubscribed rewrites the SUBACK code of a filter denied through
// DenySubscribeWith. mochi has already refused it (OnACLCheck), so nothing is
// subscribed; only the code it reports changes. The slice is the one mochi
// writes into the SUBACK.
func (h *connectHook) OnSubscribed(cl *mqttbroker.Client, pk packets.Packet, reasonCodes []byte) {
	h.b.mu.Lock()
	defer h.b.mu.Unlock()
	for i, sub := range pk.Filters {
		code, ok := h.b.deniedCode[sub.Filter]
		if !ok || i >= len(reasonCodes) {
			continue
		}
		if cl.Properties.ProtocolVersion < 5 {
			code = 0x80
		}
		reasonCodes[i] = code
	}
}

func (h *connectHook) OnConnect(cl *mqttbroker.Client, pk packets.Packet) error {
	h.b.mu.Lock()
	defer h.b.mu.Unlock()
	info := connectionInfo{
		protocolVersion: pk.ProtocolVersion,
		conn:            cl.Net.Conn,
		username:        string(pk.Connect.Username),
	}
	if tlsConn, ok := cl.Net.Conn.(*tls.Conn); ok {
		if certs := tlsConn.ConnectionState().PeerCertificates; len(certs) > 0 {
			info.peerCertificate = certs[0]
		}
	}
	h.b.connections[cl.ID] = info
	return nil
}

// freePort asks the kernel for a port and gives it straight back. Racy in
// principle, and the only option when the thing under test takes a port
// number rather than a listener.
func freePort(t testing.TB) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())
	return port
}

func waitForListener(t testing.TB, addr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the broker never started listening on %s", addr)
}
