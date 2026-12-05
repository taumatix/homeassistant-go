package mqtt

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/url"
	"sync"
	"time"

	paho311 "github.com/eclipse/paho.mqtt.golang"
)

// pahoV311Conn is the MQTT 3.1.1 brokerConn, backed by
// eclipse/paho.mqtt.golang. It exists for brokers that reject a v5 CONNECT
// outright -- NATS's MQTT gateway accepts only protocol level 4 -- so a
// caller reaches it via WithProtocolVersion(V311), never by default.
type pahoV311Conn struct {
	brokerURL     *url.URL
	clientID      string
	will          *Will
	authenticator AuthenticatorInterface
	deliver       func(topic string, payload []byte) error
	topics        func() []string
	connectionUp  func()
	tlsConfig     *tls.Config
	attempts      lastAttempt
	gate          authGate
	diag          connDiagnostics

	// ctx is stashed at connect time so the credentials provider (called
	// again on every reconnect) and the resubscribe-on-connect handler have
	// a context to work with.
	ctx    context.Context
	client paho311.Client

	// firstUp is closed when the on-connect handler has finished for the first
	// time. paho runs that handler after Connect's token completes, so without
	// waiting, a Subscribe made right after Connect is sent twice.
	firstUp     chan struct{}
	firstUpOnce sync.Once
}

func newPahoV311Conn(brokerURL *url.URL, clientID string, will *Will, authenticator AuthenticatorInterface, deliver func(topic string, payload []byte) error, topics func() []string, connectionUp func()) *pahoV311Conn {
	return &pahoV311Conn{
		brokerURL:     brokerURL,
		clientID:      clientID,
		will:          will,
		authenticator: authenticator,
		deliver:       deliver,
		topics:        topics,
		connectionUp:  connectionUp,
		diag:          discardDiagnostics(),
		firstUp:       make(chan struct{}),
	}
}

// connect blocks until the first connection succeeds, retrying in the
// background meanwhile (ConnectRetry), and leaves AutoReconnect on so drops
// after that are handled the same way. handleConnected resubscribes on both
// the initial connect and every later reconnect, because nothing here can
// assume the broker kept a session across the gap.
func (m *pahoV311Conn) connect(lifetime, dialCtx context.Context) error {
	m.ctx = lifetime

	opts := paho311.NewClientOptions().
		AddBroker(m.brokerURL.String()).
		SetClientID(m.clientID).
		SetProtocolVersion(4).
		// MQTT 3.1.1 has no SessionExpiryInterval property -- v5's way of
		// telling the broker "forget this session N seconds after I
		// disconnect" does not exist at this protocol level. CleanSession is
		// the only lever: false asks the broker to keep the session (queued
		// QoS>0 messages, subscription state) indefinitely, until the broker's
		// own housekeeping or an explicit clean-session reconnect drops it.
		// There is no way to bound that lifetime from the client side, which
		// the v5 side can.
		SetCleanSession(false).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetKeepAlive(20 * time.Second).
		// Only consulted for the TLS schemes (usesTLS); ignored for tcp. Never
		// nil, to match the v5 side rather than rely on the nil-config default,
		// which happens to floor at TLS 1.2 today but says so nowhere a reader
		// comparing the two implementations would see.
		SetTLSConfig(tlsOrFloor(m.tlsConfig)).
		SetDefaultPublishHandler(m.handleMessage).
		SetOnConnectHandler(m.handleConnected).
		SetConnectionLostHandler(m.handleConnectionLost).
		SetConnectionNotificationHandler(m.handleNotification)

	if m.will != nil {
		opts.SetBinaryWill(m.will.Topic, m.will.Payload, m.will.QoS, m.will.Retain)
	}

	if m.authenticator != nil {
		opts.SetCredentialsProvider(m.credentials)
		m.gate.install(opts)
	}

	client := paho311.NewClient(opts)
	m.client = client

	token := client.Connect()
	select {
	case <-token.Done():
	case <-dialCtx.Done():
		return m.attempts.explain(dialCtx.Err())
	}
	if err := token.Error(); err != nil {
		return err
	}
	select {
	case <-m.firstUp:
	case <-dialCtx.Done():
		return dialCtx.Err()
	}
	return nil
}

// disconnect sends DISCONNECT, allowing in-flight work 250ms to finish, and
// gives up waiting when ctx ends.
func (m *pahoV311Conn) disconnect(ctx context.Context) error {
	if m.client == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		m.client.Disconnect(250)
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *pahoV311Conn) publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if m.client == nil {
		return fmt.Errorf("MQTT connection not established")
	}
	token := m.client.Publish(topic, qos, retain, payload)
	select {
	case <-token.Done():
	case <-ctx.Done():
		return ctx.Err()
	}
	return token.Error()
}

func (m *pahoV311Conn) subscribe(ctx context.Context, topics []string) error {
	if m.client == nil || len(topics) == 0 {
		return nil
	}
	filters := make(map[string]byte, len(topics))
	for _, topic := range topics {
		filters[topic] = 1
	}
	// nil callback: messages are routed through the client-wide
	// DefaultPublishHandler (handleMessage) set at connect time, which
	// re-dispatches by wildcard match itself, rather than through
	// paho.mqtt.golang's own per-subscription router.
	token := m.client.SubscribeMultiple(filters, nil)
	select {
	case <-token.Done():
	case <-ctx.Done():
		return subackError(topics, nil, ctx.Err())
	}
	if err := token.Error(); err != nil {
		return subackError(topics, nil, err)
	}
	// paho.mqtt.golang reports a refused filter as granted-QoS 0x80 in the
	// result and leaves token.Error nil, so the code must be read here.
	granted := token.(*paho311.SubscribeToken).Result()
	codes := make([]byte, len(topics))
	for i, topic := range topics {
		codes[i] = granted[topic]
	}
	return subackError(topics, codes, nil)
}

func (m *pahoV311Conn) unsubscribe(ctx context.Context, topics []string) error {
	if m.client == nil || len(topics) == 0 {
		return nil
	}
	token := m.client.Unsubscribe(topics...)
	select {
	case <-token.Done():
	case <-ctx.Done():
		return ctx.Err()
	}
	return token.Error()
}

func (m *pahoV311Conn) handleMessage(_ paho311.Client, msg paho311.Message) {
	if err := m.deliver(msg.Topic(), msg.Payload()); err != nil {
		m.diag.log.Warn("mqtt: message callback failed", "topic", msg.Topic(), "error", err)
	}
}

// handleConnected resubscribes to every currently-registered topic and then
// notifies the caller. It runs in its own goroutine (paho.mqtt.golang invokes
// OnConnect that way), so waiting on the subscribe token here does not block
// the client's read loop.
//
// The notification is outside the topic loop deliberately: a client that only
// publishes has no subscriptions to restore and would never be told the
// connection came back — and republishing retained state is precisely what
// such a client needs the news for.
func (m *pahoV311Conn) handleConnected(_ paho311.Client) {
	defer m.firstUpOnce.Do(func() { close(m.firstUp) })
	if topics := m.topics(); len(topics) > 0 {
		m.diag.resubscribed(m, topics, m.subscribe(m.ctx, topics))
	}
	if m.connectionUp != nil {
		m.connectionUp()
	}
}

// handleNotification keeps the reason of each failed connection attempt, which
// paho otherwise only logs to its own logger while ConnectRetry tries again.
// BrokerFailed reports a dial that failed (a broker certificate that does not
// verify); Failed reports the attempt as a whole, which covers a CONNACK
// refusal and a TLS alert the broker sends once the dial has succeeded.
func (m *pahoV311Conn) handleNotification(_ paho311.Client, n paho311.ConnectionNotification) {
	var reason error
	switch n := n.(type) {
	case paho311.ConnectionNotificationBrokerFailed:
		reason = n.Reason
	case paho311.ConnectionNotificationFailed:
		reason = n.Reason
	default:
		return
	}
	m.attempts.record(reason)
	m.diag.log.Warn("mqtt: connection attempt failed", "error", reason)
}

func (m *pahoV311Conn) handleConnectionLost(_ paho311.Client, err error) {
	m.diag.log.Warn("mqtt: connection lost", "error", err)
}

// credentials is read again on every (re)connect attempt, mirroring the v5
// side's ConnectPacketBuilder calling the authenticator on each connect. paho
// calls it before it dials; a failure closes the gate, so that dial refuses
// the attempt rather than connect without credentials (see authGate).
func (m *pahoV311Conn) credentials() (string, string) {
	if m.authenticator == nil {
		return "", ""
	}
	auth, err := m.authenticator.GetAuthentication(m.ctx)
	if err != nil {
		m.gate.set(authenticatorError(err))
		return "", ""
	}
	m.gate.set(nil)
	return auth.Username, auth.Password
}
