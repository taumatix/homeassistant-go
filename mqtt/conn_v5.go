package mqtt

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	ha "github.com/taumatix/homeassistant-go"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
)

// pahoV5Conn is the MQTT 5.0 brokerConn, backed by autopaho. It is the
// implementation behind the V5 default: every broker homeassistant-go talked to before
// dual-protocol support existed (mosquitto 2.x, most cloud brokers) speaks
// v5, so this is what an unconfigured client still gets.
type pahoV5Conn struct {
	brokerURL     *url.URL
	clientID      string
	will          *Will
	authenticator AuthenticatorInterface
	deliver       func(topic string, payload []byte) error
	topics        func() []string
	connectionUp  func()
	tlsConfig     *tls.Config
	attempts      lastAttempt
	// enhanced runs WithEnhancedAuth's exchange; nil without it.
	enhanced *enhancedAuth
	// brokerUnproven is set when a broker accepted the connection but failed
	// the enhanced authentication's check of the broker itself.
	brokerUnproven atomic.Pointer[error]

	// firstUp is closed once the connection-up handler has finished for the
	// first time, so Connect does not return while it may still resubscribe.
	firstUp     chan struct{}
	firstUpOnce sync.Once
	diag        connDiagnostics

	// ctx is stashed at connect time so callbacks driven by autopaho itself
	// (OnConnectionUp, ConnectPacketBuilder) have a context to hand to the
	// authenticator and to autopaho's own Subscribe/Unsubscribe calls.
	ctx               context.Context
	connectionManager *autopaho.ConnectionManager
}

func newPahoV5Conn(brokerURL *url.URL, clientID string, will *Will, authenticator AuthenticatorInterface, deliver func(topic string, payload []byte) error, topics func() []string, connectionUp func()) *pahoV5Conn {
	return &pahoV5Conn{
		brokerURL:     brokerURL,
		clientID:      clientID,
		will:          will,
		authenticator: authenticator,
		deliver:       deliver,
		topics:        topics,
		connectionUp:  connectionUp,
		firstUp:       make(chan struct{}),
		diag:          discardDiagnostics(),
	}
}

// connect starts autopaho under lifetime (which ends the connection when
// cancelled) and waits for the first CONNACK for as long as dialCtx allows.
func (m *pahoV5Conn) connect(lifetime, dialCtx context.Context) error {
	m.ctx = lifetime

	cm, err := autopaho.NewConnection(lifetime, m.autopahoConfig())
	if err != nil {
		return err
	}
	m.connectionManager = cm

	if err := cm.AwaitConnection(dialCtx); err != nil {
		return m.attempts.explain(err)
	}
	select {
	case <-m.firstUp:
	case <-dialCtx.Done():
		return dialCtx.Err()
	}
	if err := m.brokerUnproven.Load(); err != nil {
		return *err
	}
	return nil
}

// isUp reports whether the first connection has come up already.
func (m *pahoV5Conn) isUp() bool {
	select {
	case <-m.firstUp:
		return true
	default:
		return false
	}
}

// setEnhancedAuth makes connection attempts run a's exchange.
func (m *pahoV5Conn) setEnhancedAuth(a EnhancedAuthenticator) {
	if a != nil {
		m.enhanced = &enhancedAuth{authenticator: a, attempts: &m.attempts}
	}
}

func (m *pahoV5Conn) disconnect(ctx context.Context) error {
	if m.connectionManager == nil {
		return nil
	}
	return m.connectionManager.Disconnect(ctx)
}

func (m *pahoV5Conn) publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if m.connectionManager == nil {
		return fmt.Errorf("MQTT connection not established")
	}

	publishPacket := &paho.Publish{
		Topic:   topic,
		QoS:     qos,
		Retain:  retain,
		Payload: payload,
	}

	_, err := m.connectionManager.Publish(ctx, publishPacket)
	return err
}

func (m *pahoV5Conn) subscribe(ctx context.Context, topics []string) error {
	if m.connectionManager == nil || len(topics) == 0 {
		return nil
	}
	return subscribeV5(ctx, m.connectionManager, topics)
}

// subscribeV5 sends one SUBSCRIBE and turns a failure SUBACK into a
// *SubscribeError naming the refused filters. paho already returns an error
// for a failure code, but a bare one that does not say which filter.
func subscribeV5(ctx context.Context, cm *autopaho.ConnectionManager, topics []string) error {
	subscribe := &paho.Subscribe{}
	for _, topic := range topics {
		subscribe.Subscriptions = append(subscribe.Subscriptions, paho.SubscribeOptions{Topic: topic, QoS: 1})
	}
	suback, err := cm.Subscribe(ctx, subscribe)
	if err == nil {
		return nil
	}
	var codes []byte
	if suback != nil {
		codes = suback.Reasons
	}
	return subackError(topics, codes, err)
}

func (m *pahoV5Conn) unsubscribe(ctx context.Context, topics []string) error {
	if m.connectionManager == nil || len(topics) == 0 {
		return nil
	}
	_, err := m.connectionManager.Unsubscribe(ctx, &paho.Unsubscribe{Topics: topics})
	return err
}

func (m *pahoV5Conn) autopahoConfig() autopaho.ClientConfig {
	cfg := autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{m.brokerURL},
		TlsCfg:                        tlsOrFloor(m.tlsConfig),
		KeepAlive:                     20,
		ReconnectBackoff:              m.handlePahoReconnectBackoff,
		CleanStartOnInitialConnection: false,
		SessionExpiryInterval:         60,
		OnConnectionDown:              m.handlePahoConnectionDown,
		OnConnectionUp:                m.handlePahoConnectionUp,
		OnConnectError:                m.handlePahoConnectError,
		ConnectPacketBuilder:          m.buildPahoConnectPacket,
		ClientConfig: paho.ClientConfig{
			ClientID:      m.clientID,
			OnClientError: m.onPahoClientError,
			OnPublishReceived: []func(paho.PublishReceived) (bool, error){
				m.handlePahoPublishReceived,
			},
			OnServerDisconnect: m.handlePahoServerDisconnect,
		},
	}
	// Set only when used: a nil *enhancedAuth in the interface field would
	// look configured to paho.
	if m.enhanced != nil {
		cfg.AuthHandler = m.enhanced
	}
	return cfg
}

func (m *pahoV5Conn) handlePahoPublishReceived(pr paho.PublishReceived) (bool, error) {
	if pr.Packet == nil {
		return false, errors.New("publish packet is nil")
	}
	if err := m.deliver(pr.Packet.Topic, pr.Packet.Payload); err != nil {
		return false, err
	}
	return true, nil
}

func (m *pahoV5Conn) handlePahoServerDisconnect(d *paho.Disconnect) {
	if d.Properties != nil {
		m.diag.log.Warn("mqtt: server requested disconnect",
			"reason_code", ReasonCode(d.ReasonCode), "reason", d.Properties.ReasonString)
	} else {
		m.diag.log.Warn("mqtt: server requested disconnect", "reason_code", ReasonCode(d.ReasonCode))
	}
}

func (m *pahoV5Conn) handlePahoConnectError(err error) {
	if connackErr, ok := err.(*autopaho.ConnackError); ok {
		err = MQTTError(connackErr.ReasonCode)
	}
	m.attempts.record(err)
	m.diag.log.Warn("mqtt: connection attempt failed", "error", err)
}

func (m *pahoV5Conn) handlePahoReconnectBackoff(attempt int) time.Duration {
	return time.Duration(attempt) * 10 * time.Second
}

func (m *pahoV5Conn) onPahoClientError(err error) {
	m.diag.log.Warn("mqtt: client error", "error", err)
}

func (m *pahoV5Conn) handlePahoConnectionDown() bool {
	return true
}

// handlePahoConnectionUp resubscribes to every currently-registered topic and
// then notifies the caller. It fires on the first connection as well as every
// reconnect, since autopaho's own session (even with
// CleanStartOnInitialConnection false) is not guaranteed to have survived on
// the broker side.
//
// The notification is outside the topic loop deliberately: a client that only
// publishes has no subscriptions to restore and would never be told the
// connection came back — and republishing retained state is precisely what
// such a client needs the news for.
func (m *pahoV5Conn) handlePahoConnectionUp(cm *autopaho.ConnectionManager, connAck *paho.Connack) {
	reconnect := m.isUp()
	defer m.firstUpOnce.Do(func() { close(m.firstUp) })
	if m.enhanced != nil {
		// The broker accepted us; with SCRAM it must also prove it knows the
		// password. One that does not is not talked to, and not retried:
		// retrying would reach the same broker.
		if err := m.enhanced.finish(connAck); err != nil {
			m.brokerUnproven.Store(&err)
			m.diag.log.Error("mqtt: broker failed enhanced authentication; disconnecting", "error", err)
			// Connect returns the error on the first connection. On a later
			// one nobody is waiting, so it goes to Client.Err and WithOnError.
			if reconnect {
				m.diag.unhealthy(err)
			}
			// Disconnect waits for autopaho, whose goroutine is running this.
			if cm != nil {
				go func() { _ = cm.Disconnect(context.WithoutCancel(m.ctx)) }()
			}
			return
		}
	}
	if topics := m.topics(); len(topics) > 0 {
		m.diag.resubscribed(m, topics, subscribeV5(m.ctx, cm, topics))
	}
	if m.connectionUp != nil {
		m.connectionUp()
	}
}

func (m *pahoV5Conn) buildPahoConnectPacket(connect *paho.Connect, url *url.URL) (*paho.Connect, error) {
	// The will is set before the authenticator check: an anonymous connection
	// needs its Last Will just as much as an authenticated one, and returning
	// early first would silently drop it for every broker without auth.
	if m.will != nil {
		connect.WillMessage = &paho.WillMessage{
			Topic:   m.will.Topic,
			Payload: m.will.Payload,
			QoS:     m.will.QoS,
			Retain:  m.will.Retain,
		}
	}

	if m.enhanced != nil {
		if err := m.enhanced.start(m.ctx, connect); err != nil {
			return nil, err
		}
	}

	if m.authenticator == nil {
		return connect, nil
	}
	auth, err := m.authenticator.GetAuthentication(m.ctx)
	if err != nil {
		return nil, err
	}
	connect.UsernameFlag = true
	connect.PasswordFlag = true
	connect.Username = auth.Username
	connect.Password = []byte(auth.Password)
	// Only credentials with an expiry still ahead bound the session; the rest
	// keep the interval autopaho already set, as an anonymous client does. A
	// zero ExpiresAt means they do not expire, and a negative duration
	// converted to uint32 is implementation-defined (amd64 sent 0x80000000,
	// about 68 years).
	if remaining := time.Until(auth.ExpiresAt); !auth.ExpiresAt.IsZero() && remaining > 0 {
		if connect.Properties == nil {
			connect.Properties = &paho.ConnectProperties{}
		}
		connect.Properties.SessionExpiryInterval = ha.P(uint32(min(remaining.Seconds(), math.MaxUint32)))
	}
	return connect, nil
}
