package mqtt

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ha "github.com/taumatix/homeassistant-go"

	"github.com/google/uuid"
)

const (
	AllTopics = "#"
)

type ReasonCode int

func (c ReasonCode) String() string {
	return fmt.Sprintf("0x%02X", int(c))
}

func (c ReasonCode) MQTTError() *MQTTReasonCode {
	code, ok := mqttReasonCodes[c]
	if !ok {
		return nil
	}
	return &code
}

func (c ReasonCode) Name() string {
	mqttError := c.MQTTError()
	if mqttError == nil {
		return "Unknown"
	}
	return c.MQTTError().Name
}

func (c ReasonCode) Description() string {
	mqttError := c.MQTTError()
	if mqttError == nil {
		return "Unknown"
	}
	return mqttError.Details
}

// AuthenticatorInterface is an interface that allows to get an authenticated session
// and renew it as it gets expired.
type AuthenticatorInterface interface {
	GetAuthentication(ctx context.Context) (*AuthenticationData, error)
}

type AuthenticationData struct {
	Username  string
	Password  string
	ExpiresAt time.Time
}

func (c MQTTError) Error() string {
	return fmt.Sprintf("%d (%s): %s", int(c), ReasonCode(c).Name(), ReasonCode(c).Description())
}

type MQTTReasonCode struct {
	ReasonCode ReasonCode
	Name       string
	Packets    []string
	Details    string
}

type MQTTError ReasonCode

// MessageCallback receives MQTT messages for a subscription.
type MessageCallback func(message Message) error

// Client talks to Home Assistant over an MQTT broker. It can act as a
// device (publish discovery configs and serve state/command topics, see Device
// and the domain packages' NewDevice) and as a controller for MQTT-discovered
// entities. For the HTTP REST and WebSocket APIs, see package api.
//
// # Options and live settings
//
// Configuration is split by when it is read. What a connection is built from
// is fixed when Connect runs and is only an option: WithBroker,
// WithProtocolVersion, WithClientID, WithWill, the authenticator passed to
// Connect and WithOnConnectionUp. Changing them later would need a new
// connection, so there is deliberately no setter.
//
// What is read on every use is a live setting: the logger, the error callback,
// the discovery prefix, the state QoS and retain defaults, the Subscribe
// timeout and the topic root. Each has an option (WithLogger, WithOnError,
// WithDiscoveryPrefix, WithStateQoS, WithStateRetain, WithSubscribeTimeout,
// WithTopicRoot) for the initial value and a goroutine-safe setter on the
// Client (SetLogger, ...) to tune it while running; Settings returns a
// snapshot. Nothing derived from a setting is cached, so a change applies to
// the next publish or log record, never retroactively to what is already
// announced.
type Client struct {
	clientID     string
	will         *Will
	brokerURL    *url.URL
	brokerErr    error
	tlsConfig    *tls.Config
	enhancedAuth EnhancedAuthenticator
	// resubscribeBackoff is the first delay of the resubscribe retry; zero
	// means one second. Tests shorten it.
	resubscribeBackoff time.Duration
	// resubscribeMaxBackoff caps the retry delay; zero means 30 seconds.
	resubscribeMaxBackoff time.Duration
	protocolVersion       ProtocolVersion
	onConnectionUp        func()
	settings              *settingsStore
	streaming             atomic.Pointer[streamingManager]

	// healthErr is the failure of the latest resubscribe after a reconnect,
	// nil while subscriptions are in place. See Err.
	healthMu  sync.Mutex
	healthErr error

	m             sync.Mutex
	subscriptions registry

	// discoveries mirrors the discovery topics subscribed to by discovery.
	discoveries discoveryStore
	// trackers holds the state of the entities being followed.
	trackers trackerStore
}

type Option func(*Client)

// WithClientID sets the MQTT client identifier used when connecting to
// the broker. When unset, a random "ha-" prefixed identifier is generated.
func WithClientID(clientID string) Option {
	return func(c *Client) {
		c.clientID = clientID
	}
}

// WithBroker sets the MQTT broker URL (e.g. "tcp://localhost:1883").
//
// A URL that does not parse is not dropped silently: Connect returns the
// parse error.
func WithBroker(mqttURL string) Option {
	return func(c *Client) {
		u, err := url.Parse(mqttURL)
		if err != nil {
			c.brokerURL, c.brokerErr = nil, fmt.Errorf("mqtt: invalid broker URL: %w", err)
			return
		}
		c.brokerURL, c.brokerErr = u, nil
	}
}

// WithDiscoveryPrefix sets the Home Assistant discovery prefix used to
// discover entities and publish devices. Defaults to "homeassistant".
func WithDiscoveryPrefix(prefix string) Option {
	return func(c *Client) {
		c.SetDiscoveryPrefix(prefix)
	}
}

// Will is the MQTT Last Will and Testament: a message the broker publishes on
// the client's behalf if the connection drops without a clean disconnect.
type Will struct {
	Topic   string
	Payload []byte
	QoS     byte
	Retain  bool
}

// WithWill registers a Last Will and Testament.
//
// Without one, a device served by this client keeps whatever availability it
// last published. Device.Close reports "offline" on an orderly shutdown, but
// SIGKILL, an OOM kill or a lost node never reach that code, so Home Assistant
// goes on showing every entity as available indefinitely. Registering the
// availability topic as a will lets the broker say it for you.
//
//	c := mqtt.NewClient(
//	    mqtt.WithBroker(url),
//	    mqtt.WithWill(mqtt.Will{
//	        Topic:   "myapp/availability",
//	        Payload: []byte("offline"),
//	        QoS:     1,
//	        Retain:  true,
//	    }),
//	)
//
// The will must be retained to be useful for availability: Home Assistant
// needs to read it when it next starts, not only while it is connected.
func WithWill(will Will) Option {
	return func(c *Client) {
		c.will = &will
	}
}

// WithOnConnectionUp registers a callback fired once the client is connected
// and its subscriptions are back in place — on the first connection and again
// on every reconnect after a drop.
//
// It is the seam a device needs to republish its retained state. Retained
// discovery configs and states are the broker's memory, not the client's, and
// a broker restarted without persistence forgets all of them; the reconnect
// that follows is the only trace of that a client can observe. Without this
// hook a device announces its entities once and can never bring them back,
// leaving Home Assistant showing entities nothing will ever update.
//
// The callback runs on its own goroutine, so it may publish: the connection
// handlers it fires from share a goroutine with MQTT acknowledgement
// processing, and publishing inline from there deadlocks. It fires more than
// once by design — make it idempotent.
func WithOnConnectionUp(fn func()) Option {
	return func(c *Client) {
		c.onConnectionUp = fn
	}
}

// WithLogger sends the client's diagnostics -- refused subscriptions, failed
// resubscribes, connection errors, server disconnects -- to logger. Without it
// they are discarded: a library writing to stdout corrupts the embedding
// program's own output, and one writing to slog.Default overrides a choice the
// embedder never made. Pass slog.Default() to opt in to the process-wide
// logger. A nil logger leaves the default in place.
//
// Failures are logged at Error level when the client's subscriptions are
// affected, and at Warn for connection-level events autopaho or paho retries
// by itself.
func WithLogger(logger *slog.Logger) Option {
	return func(c *Client) {
		c.SetLogger(logger)
	}
}

// WithOnError registers a callback for failures that have no caller to return
// to: today, a resubscribe after a reconnect that the broker refused or that
// could not complete. Such a failure leaves the client connected and silent,
// so it is the only signal that messages have stopped because of the client
// and not the device. Client.Err reports the same condition by polling.
//
// The callback runs on its own goroutine and may fire more than once, once per
// failed reconnect. It receives a *SubscribeError.
func WithOnError(fn func(error)) Option {
	return func(c *Client) {
		c.SetOnError(fn)
	}
}

// Err reports whether the client is currently deaf: it returns the
// *SubscribeError from the most recent resubscribe after a reconnect if that
// failed, and nil once a later resubscribe succeeds or while nothing has gone
// wrong. A refused Subscribe is not reported here -- it is returned to its
// caller, and its callback is not registered.
//
// A non-nil Err means the connection is up and Done is open yet some
// subscriptions are not in place, so callbacks for them will not fire.
func (c *Client) Err() error {
	c.healthMu.Lock()
	defer c.healthMu.Unlock()
	return c.healthErr
}

func (c *Client) setHealth(err error) {
	c.healthMu.Lock()
	c.healthErr = err
	c.healthMu.Unlock()
	if onError := c.settings.get().OnError; err != nil && onError != nil {
		go onError(err)
	}
}

// reportDrop hands d to the WithOnDrop callback, if there is one.
func (c *Client) reportDrop(d Drop) {
	if onDrop := c.settings.get().OnDrop; onDrop != nil {
		onDrop(d)
	}
}

func NewClient(options ...Option) *Client {
	c := &Client{protocolVersion: V5, settings: newSettingsStore()}
	for _, option := range options {
		option(c)
	}
	return c
}

// Message is an MQTT message delivered to subscription callbacks. The payload
// is the raw bytes received from the broker; use JSON to decode structured
// payloads.
type Message struct {
	Topic   string
	Payload []byte
}

// JSON decodes the message payload into v.
func (m Message) JSON(v any) error {
	return json.Unmarshal(m.Payload, v)
}

type streamingManager struct {
	ClientID        string
	Authenticator   AuthenticatorInterface
	will            *Will
	tlsConfig       *tls.Config
	enhancedAuth    EnhancedAuthenticator
	protocolVersion ProtocolVersion
	onConnectionUp  func()
	log             *slog.Logger
	setHealth       func(error)
	reportDrop      func(Drop)
	connMu          sync.RWMutex
	conn            brokerConn
	subscriptions   registry
	// subscribers holds each subscription's delivery queue, by subscription
	// ID, created on first delivery and closed once the subscription is gone.
	subscribers map[string]*subscriber
	// dirty is set by a failed subscribe; the next one re-sends every filter.
	dirty bool
	// m guards subscriptions, subscribers and dirty. dispatch takes it, on the
	// goroutine which reads the SUBACKs, so it is never held while waiting for
	// the broker; updating is what keeps changes of the filters in turn.
	m        sync.Mutex
	updating sync.Mutex

	// retrying is set while a resubscribe retry loop runs; retryBase is its
	// first delay (tests shorten it) and subscribeTimeout bounds each attempt.
	retrying         atomic.Bool
	retryBase        time.Duration
	retryMax         time.Duration
	subscribeTimeout func() time.Duration

	streamingURL *url.URL
	stop         context.CancelFunc
	ctx          context.Context
}

type Subscription struct {
	ID    string
	Topic string
}

// Subscribe registers a callback for the provided topic filter (MQTT
// wildcards + and # are supported). The MQTT connection is shared across
// subscriptions and is managed by the client. The returned subscription can be
// used to unsubscribe later on.
//
// On a connected client Subscribe waits for the broker's SUBACK, at most
// Settings.SubscribeTimeout (WithSubscribeTimeout, default 10s) and never
// longer than ctx allows. A timeout is returned as a *SubscribeError wrapping
// context.DeadlineExceeded and the callback is not registered. After any
// failed attempt the next Subscribe re-sends every filter, not only the new
// one, since a filter whose SUBACK was lost may or may not be in place.
func (c *Client) Subscribe(ctx context.Context, topic string, callback MessageCallback) (*Subscription, error) {
	if callback == nil {
		return nil, fmt.Errorf("callback must not be nil")
	}
	return c.subscribe(ctx, topic, registration{callback: callback})
}

// SubscribeUnbounded is Subscribe with a queue that has no limit, for messages
// which must not be lost: a broker sends a retained message once, and Subscribe
// drops the oldest waiting one past 256. Delivery is otherwise the same, so the
// callback may block and may call the client. While it is behind, what is
// waiting is held in memory.
func (c *Client) SubscribeUnbounded(ctx context.Context, topic string, callback MessageCallback) (*Subscription, error) {
	if callback == nil {
		return nil, fmt.Errorf("callback must not be nil")
	}
	return c.subscribe(ctx, topic, registration{callback: callback, unbounded: true})
}

// Drop says that a subscription made with Subscribe discarded a message because
// its callback was behind.
type Drop struct {
	// Topic is the topic of the message that arrived at the full queue.
	Topic string
	// Total is how many the subscription has dropped so far.
	Total uint64
}

// WithOnDrop registers a callback for messages Subscribe discards. Calls for one
// subscription do not overlap, and drops made while one runs are reported by
// Total in the next.
func WithOnDrop(fn func(Drop)) Option {
	return func(c *Client) {
		c.SetOnDrop(fn)
	}
}

// subscribeInline is Subscribe for a callback which loses nothing: it runs on
// the connection's receive path, for one message at a time, instead of behind a
// bounded queue. Receiving waits for it, which is what bounds the memory a
// burst takes. It must be quick and must not call the broker.
func (c *Client) subscribeInline(ctx context.Context, topic string, callback MessageCallback) (*Subscription, error) {
	return c.subscribe(ctx, topic, registration{callback: callback, inline: true})
}

func (c *Client) subscribe(ctx context.Context, topic string, how registration) (*Subscription, error) {
	subscription := Subscription{ID: uuid.New().String(), Topic: topic}
	c.register(&subscription, how)
	manager := c.streaming.Load()
	if manager == nil {
		return &subscription, nil
	}

	ctx, cancel := context.WithTimeout(ctx, c.settings.get().SubscribeTimeout)
	defer cancel()
	// The broker did not grant it if this fails, so nothing will ever call it back.
	err := manager.update(ctx, c.snapshotSubscriptions, func() { c.unregisterCallback(&subscription) })
	if err != nil {
		return nil, err
	}
	return &subscription, nil
}

func (c *Client) Unsubscribe(ctx context.Context, subscription *Subscription) error {
	if subscription == nil {
		return fmt.Errorf("subscription must not be nil")
	}
	c.unregisterCallback(subscription)
	manager := c.streaming.Load()
	if manager == nil {
		return nil
	}
	return manager.update(ctx, c.snapshotSubscriptions, nil)
}

// Publish publishes a message to the specified MQTT topic
func (c *Client) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	manager := c.streaming.Load()
	if manager == nil {
		return fmt.Errorf("MQTT connection not established")
	}
	return manager.publish(ctx, topic, payload, qos, retain)
}

// PublishDiscovery publishes a Home Assistant MQTT discovery message
func (c *Client) PublishDiscovery(ctx context.Context, ref ha.ObjectRef, schema ha.MQTTDiscoverySchema, discoveryPrefix string) error {
	configTopic, err := ref.ConfigTopic(discoveryPrefix)
	if err != nil {
		return fmt.Errorf("failed to generate config topic: %w", err)
	}

	payload, err := json.Marshal(schema)
	if err != nil {
		return fmt.Errorf("failed to marshal discovery schema: %w", err)
	}

	return c.Publish(ctx, configTopic, payload, 1, true)
}

// registration is the callback of one subscription and how it is delivered.
type registration struct {
	callback MessageCallback
	// inline delivers on the receive path; see subscribeInline.
	inline bool
	// unbounded queues without dropping; see SubscribeUnbounded.
	unbounded bool
}

// registry holds the registrations by topic filter and subscription ID.
type registry map[string]map[string]registration

func (r registry) add(topic, id string, how registration) {
	if _, ok := r[topic]; !ok {
		r[topic] = map[string]registration{}
	}
	r[topic][id] = how
}

// with returns the registrations of both.
func (r registry) with(other registry) registry {
	all := registry{}
	for _, source := range []registry{r, other} {
		for topic, subscriptions := range source {
			for id, how := range subscriptions {
				all.add(topic, id, how)
			}
		}
	}
	return all
}

func (c *Client) register(subscription *Subscription, how registration) {
	c.m.Lock()
	defer c.m.Unlock()
	if c.subscriptions == nil {
		c.subscriptions = registry{}
	}
	c.subscriptions.add(subscription.Topic, subscription.ID, how)
}

// snapshotSubscriptions returns a deep copy of the subscription registry. The
// streaming manager must never share the live maps: updateSubscriptions
// detects topics to (un)subscribe by diffing its previous state against the
// new one, which only works when each update gets its own copy.
func (c *Client) snapshotSubscriptions() registry {
	c.m.Lock()
	defer c.m.Unlock()
	return c.subscriptions.with(nil)
}

func (c *Client) unregisterCallback(subscription *Subscription) {
	c.m.Lock()
	defer c.m.Unlock()
	if _, ok := c.subscriptions[subscription.Topic]; !ok {
		return
	}
	delete(c.subscriptions[subscription.Topic], subscription.ID)
	if len(c.subscriptions[subscription.Topic]) == 0 {
		delete(c.subscriptions, subscription.Topic)
	}
}

func (c *Client) Done() <-chan struct{} {
	existing := c.streaming.Load()
	if existing == nil {
		return nil
	}
	return existing.ctx.Done()
}

// ErrAlreadyConnected is returned by Connect when the client is already
// connected. Close it first to connect again.
var ErrAlreadyConnected = errors.New("mqtt: client is already connected")

// Connect connects to the MQTT broker and starts dispatching messages to
// registered subscriptions.
//
// ctx bounds only the dial and the initial connect: if it is cancelled or
// times out before the broker accepts the connection, Connect returns its
// error and nothing is left running. Once Connect has returned nil, ctx plays
// no part -- cancelling it does not tear the connection down, so a device can
// still publish its offline availability afterwards. The connection lives
// until Close is called.
//
// A second Connect on a connected client returns ErrAlreadyConnected.
func (c *Client) Connect(ctx context.Context, authenticator AuthenticatorInterface) error {
	if c.brokerErr != nil {
		return c.brokerErr
	}
	if c.brokerURL == nil {
		return errors.New("mqtt: no broker configured; use WithBroker")
	}
	tlsConfig, err := connectionTLS(c.tlsConfig, c.brokerURL)
	if err != nil {
		return err
	}
	if c.enhancedAuth != nil && c.protocolVersion == V311 {
		return errEnhancedAuthNeedsV5
	}
	// The connection's own lifetime is detached from ctx; Close ends it.
	lifetime, stop := context.WithCancel(context.WithoutCancel(ctx))

	clientID := c.clientID
	if clientID == "" {
		clientID = "ha-" + uuid.New().String()
	}

	candidate := &streamingManager{
		ClientID:        clientID,
		Authenticator:   authenticator,
		will:            c.will,
		tlsConfig:       tlsConfig,
		enhancedAuth:    c.enhancedAuth,
		protocolVersion: c.protocolVersion,
		onConnectionUp:  c.onConnectionUp,
		log:             slog.New(&liveHandler{store: c.settings}),
		setHealth:       c.setHealth,
		reportDrop:      c.reportDrop,
		streamingURL:    c.brokerURL,
		subscriptions:   c.snapshotSubscriptions(),
		ctx:             lifetime,
		stop:            stop,
		retryBase:       c.resubscribeBackoff,
		retryMax:        c.resubscribeMaxBackoff,
		subscribeTimeout: func() time.Duration {
			return c.settings.get().SubscribeTimeout
		},
	}

	if !c.streaming.CompareAndSwap(nil, candidate) {
		stop()
		return ErrAlreadyConnected
	}
	if err := candidate.connect(ctx); err != nil {
		// Do not leave a half-built manager registered: a later Connect would
		// otherwise be refused and a later Publish would find no connection.
		c.streaming.CompareAndSwap(candidate, nil)
		stop()
		return err
	}
	return nil
}

// Close disconnects from the MQTT broker: it sends DISCONNECT, waits for the
// connection to terminate and returns what went wrong doing so. ctx bounds
// the wait; on expiry the connection is torn down anyway and ctx's error is
// returned. Registered subscriptions are kept and resubscribed on the next
// Connect. Closing a client that is not connected returns nil.
//
// Close ends the connection, so anything that must still be published --
// device offline availability -- has to be sent first (Device.Close does
// exactly that) while the connection is up.
func (c *Client) Close(ctx context.Context) error {
	existing := c.streaming.Load()
	if existing == nil || !c.streaming.CompareAndSwap(existing, nil) {
		// not connected, or another Close won the race
		return nil
	}
	return existing.close(ctx)
}

// close sends DISCONNECT within ctx, then releases the connection's
// goroutines whether or not that succeeded.
func (m *streamingManager) close(ctx context.Context) error {
	var err error
	if conn := m.getConn(); conn != nil {
		if derr := conn.disconnect(ctx); derr != nil {
			err = fmt.Errorf("mqtt: disconnect: %w", derr)
		}
	}
	m.stop()
	<-m.ctx.Done()
	return err
}

func (m *streamingManager) getConn() brokerConn {
	m.connMu.RLock()
	defer m.connMu.RUnlock()
	return m.conn
}

// connect builds the version-specific brokerConn selected by
// streamingManager.protocolVersion and brings it up, bounding only the initial
// connect by dialCtx. Both implementations are
// handed the same three seams: the will and authenticator to fold into their
// own connect packet, dispatch to deliver inbound messages into the shared
// callback registry, and currentTopics so they can resubscribe on their own
// terms after a reconnect.
func (m *streamingManager) connect(dialCtx context.Context) error {
	var conn brokerConn
	diag := connDiagnostics{log: m.log, resubscribed: m.resubscribed, unhealthy: m.setHealth}
	switch m.protocolVersion {
	case V311:
		v311 := newPahoV311Conn(m.streamingURL, m.ClientID, m.will, m.Authenticator, m.dispatch, m.currentTopics, m.notifyConnectionUp)
		v311.diag = diag
		v311.tlsConfig = m.tlsConfig
		conn = v311
	default:
		v5 := newPahoV5Conn(m.streamingURL, m.ClientID, m.will, m.Authenticator, m.dispatch, m.currentTopics, m.notifyConnectionUp)
		v5.diag = diag
		v5.tlsConfig = m.tlsConfig
		v5.setEnhancedAuth(m.enhancedAuth)
		conn = v5
	}

	if err := conn.connect(m.ctx, dialCtx); err != nil {
		// Stop any background retrying the implementation started.
		abandon, cancel := context.WithTimeout(context.WithoutCancel(dialCtx), time.Second)
		defer cancel()
		_ = conn.disconnect(abandon)
		return err
	}
	m.connMu.Lock()
	m.conn = conn
	m.connMu.Unlock()
	return nil
}

// connDiagnostics is what a brokerConn needs to say about itself: a logger,
// and the seam that records whether the resubscribe after a (re)connect
// worked. Both implementations share it so the report is identical.
type connDiagnostics struct {
	log          *slog.Logger
	resubscribed func(conn brokerConn, topics []string, err error)
	// unhealthy reports a failure no caller is waiting for, to Client.Err
	// and WithOnError.
	unhealthy func(error)
}

// discardDiagnostics is a brokerConn's state before connect hands it the
// client's own: silent, so a conn built directly (as tests do) cannot panic.
func discardDiagnostics() connDiagnostics {
	return connDiagnostics{
		log:          slog.New(slog.DiscardHandler),
		resubscribed: func(brokerConn, []string, error) {},
		unhealthy:    func(error) {},
	}
}

// resubscribed records the outcome of restoring subscriptions after a
// connection came up. A failure here leaves the client connected and deaf, so
// it is logged at Error, handed to the client's health state and retried with
// backoff until it works, which clears the health error.
func (m *streamingManager) resubscribed(conn brokerConn, topics []string, err error) {
	if err != nil {
		m.log.Error("mqtt: resubscribe after reconnect failed; the client will not receive these topics",
			"topics", topics, "error", err)
	}
	if m.setHealth != nil {
		m.setHealth(err)
	}
	if err != nil {
		m.retryResubscribe(conn, err)
	}
}

const maxResubscribeBackoff = 30 * time.Second

// retryResubscribe re-sends the filters the broker did not grant, with
// exponential backoff, until it has granted or refused for good every one of
// them or the connection is closed. failed is the error of the resubscribe that
// started it: its per-filter codes say which filters to retry, and a filter
// refused for good (0x87, 0x8F ...) is dropped from the loop and leaves the
// client's health error set to a *SubscribeError naming it. The unspecified
// failure 0x80 is retried at the capped backoff. One retry loop runs at a
// time; a reconnect while it runs reports through resubscribed as usual and
// the loop carries on.
func (m *streamingManager) retryResubscribe(conn brokerConn, failed error) {
	if !m.retrying.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer m.retrying.Store(false)
		delay := m.retryBase
		if delay <= 0 {
			delay = time.Second
		}
		maxDelay := m.retryMax
		if maxDelay <= 0 {
			maxDelay = maxResubscribeBackoff
		}
		var pending []string // nil: every registered filter
		refused := &SubscribeError{}
		allRetryable := true
		step := func(err error) (ambiguous bool) {
			var sub *SubscribeError
			if !errors.As(err, &sub) {
				return false
			}
			var retry []string
			var more *SubscribeError
			retry, more, ambiguous = splitRefusals(sub)
			refused.Topics = append(refused.Topics, more.Topics...)
			refused.Codes = append(refused.Codes, more.Codes...)
			refused.Err = more.Err
			if len(more.Topics) > 0 || len(sub.Codes) > 0 {
				pending, allRetryable = retry, false
			}
			return ambiguous
		}
		if step(failed) {
			delay = maxDelay
		}
		for {
			if !allRetryable && len(pending) == 0 {
				m.finishRetry(refused)
				return
			}
			select {
			case <-m.ctx.Done():
				return
			case <-time.After(delay):
			}
			topics := m.retryTopics(pending, allRetryable)
			if len(topics) == 0 {
				m.finishRetry(refused)
				return
			}
			timeout := DefaultSubscribeTimeout
			if m.subscribeTimeout != nil {
				timeout = m.subscribeTimeout()
			}
			ctx, cancel := context.WithTimeout(m.ctx, timeout)
			err := conn.subscribe(ctx, topics)
			cancel()
			if err == nil {
				m.log.Info("mqtt: resubscribe succeeded after retry", "topics", topics)
				m.finishRetry(refused)
				return
			}
			pending, allRetryable = topics, false
			if step(err) {
				delay = maxDelay
			} else {
				delay = min(delay*2, maxDelay)
			}
			m.log.Warn("mqtt: resubscribe retry failed", "topics", topics, "error", err, "next_in", delay)
		}
	}()
}

// retryTopics is the filters the next attempt sends: the failed ones that are
// still registered, or every registered filter when the failure named none.
func (m *streamingManager) retryTopics(pending []string, all bool) []string {
	current := m.currentTopics()
	if all {
		return current
	}
	registered := make(map[string]bool, len(current))
	for _, topic := range current {
		registered[topic] = true
	}
	var topics []string
	for _, topic := range pending {
		if registered[topic] {
			topics = append(topics, topic)
		}
	}
	sort.Strings(topics)
	return topics
}

// finishRetry ends a retry loop: every filter is now granted or refused for
// good, so the next Subscribe need not re-send everything, and the health
// error is the refusals that remain, or nil.
func (m *streamingManager) finishRetry(refused *SubscribeError) {
	m.m.Lock()
	m.dirty = false
	m.m.Unlock()
	if len(refused.Topics) > 0 {
		m.log.Error("mqtt: the broker refused these filters for good; not retrying them",
			"topics", refused.Topics, "codes", refused.Codes)
		m.setHealth(refused)
		return
	}
	m.setHealth(nil)
}

// notifyConnectionUp is the connection-up seam handed to brokerConn. It runs
// the caller's callback on a goroutine of its own: both implementations invoke
// this from the library's own connection handler, which shares a goroutine
// with acknowledgement processing, so a callback publishing inline would wait
// on an ack that cannot be read until it returns.
func (m *streamingManager) notifyConnectionUp() {
	if m.onConnectionUp == nil {
		return
	}
	go m.onConnectionUp()
}

// currentTopics is the resubscribe seam handed to brokerConn: a v5 or v311
// connection has no way to know which topics are live except by asking, since
// the registry it must resubscribe to on reconnect lives here, not in it.
func (m *streamingManager) currentTopics() []string {
	m.m.Lock()
	defer m.m.Unlock()
	topics := make([]string, 0, len(m.subscriptions))
	for topic := range m.subscriptions {
		topics = append(topics, topic)
	}
	return topics
}

// dispatch hands a message to every subscription whose topic filter matches.
// A Subscribe callback runs on its subscription's worker (see subscriber), so a
// slow one cannot hold up the connection; an inline one has run when this
// returns. Callback errors are logged, not returned.
func (m *streamingManager) dispatch(topic string, payload []byte) error {
	for _, sub := range m.getSubscribers(topic) {
		sub.deliver(Message{Topic: topic, Payload: payload}, m.log)
	}
	return nil
}

func (m *streamingManager) getSubscribers(topic string) []*subscriber {
	m.m.Lock()
	defer m.m.Unlock()
	var subs []*subscriber
	for pattern, subscriptions := range m.subscriptions {
		if !matchTopicFilter(topic, pattern) {
			continue
		}
		for id, how := range subscriptions {
			sub, ok := m.subscribers[id]
			if !ok {
				if m.subscribers == nil {
					m.subscribers = map[string]*subscriber{}
				}
				sub = &subscriber{cb: how.callback, inline: how.inline, unbounded: how.unbounded, onDrop: m.reportDrop}
				m.subscribers[id] = sub
			}
			subs = append(subs, sub)
		}
	}
	return subs
}

// pruneSubscribers closes the delivery queue of every subscription that is no
// longer registered. The caller holds m.m.
func (m *streamingManager) pruneSubscribers() {
	live := map[string]bool{}
	for _, subscriptions := range m.subscriptions {
		for id := range subscriptions {
			live[id] = true
		}
	}
	for id, sub := range m.subscribers {
		if !live[id] {
			sub.close()
			delete(m.subscribers, id)
		}
	}
}

// updateSubscriptions makes newSubscriptions the registrations in place.
func (m *streamingManager) updateSubscriptions(ctx context.Context, newSubscriptions registry) error {
	return m.update(ctx, func() registry { return newSubscriptions }, nil)
}

// update makes what current returns the registrations in place. current is
// called with the update lock held: a copy taken before queueing for it can be
// older than one applied before it, and applying that takes a newer
// subscription away. onError, if set, runs under the lock when the update fails,
// so the next update does not copy what this one failed to establish.
func (m *streamingManager) update(ctx context.Context, current func() registry, onError func()) error {
	if m == nil {
		return nil
	}
	m.updating.Lock()
	defer m.updating.Unlock()
	newSubscriptions := current()
	fail := func(err error) error {
		if onError != nil {
			onError()
		}
		return err
	}
	if conn := m.getConn(); conn != nil {
		previous, dirty := m.registered()
		var unsubscribeTopics []string
		for topic := range previous {
			if _, ok := newSubscriptions[topic]; !ok {
				unsubscribeTopics = append(unsubscribeTopics, topic)
			}
		}
		if len(unsubscribeTopics) > 0 {
			if err := conn.unsubscribe(ctx, unsubscribeTopics); err != nil {
				m.log.Error("mqtt: failed to unsubscribe", "topics", unsubscribeTopics, "error", err)
				return fail(err)
			}
		}
		// Normally only the new filters go out. After a failed attempt every
		// filter does: a SUBACK that was lost or refused leaves the broker's
		// view of the session unknown, and re-sending is idempotent.
		var subscribeTopics []string
		for topic := range newSubscriptions {
			if _, ok := previous[topic]; dirty || !ok {
				subscribeTopics = append(subscribeTopics, topic)
			}
		}
		sort.Strings(subscribeTopics)
		if len(subscribeTopics) > 0 {
			// Retained messages follow the SUBACK at once, so the new callbacks
			// must be in place before the SUBSCRIBE goes out.
			m.install(previous.with(newSubscriptions), dirty)
			if err := conn.subscribe(ctx, subscribeTopics); err != nil {
				m.install(previous, true)
				m.log.Error("mqtt: subscribe failed", "topics", subscribeTopics, "error", err)
				return fail(err)
			}
		}
	}

	m.install(newSubscriptions, false)
	return nil
}

// registered returns the registrations in place, which are never modified, and
// whether the last subscribe failed.
func (m *streamingManager) registered() (registry, bool) {
	m.m.Lock()
	defer m.m.Unlock()
	return m.subscriptions, m.dirty
}

// install replaces the registrations and closes the queues of those gone.
func (m *streamingManager) install(subscriptions registry, dirty bool) {
	m.m.Lock()
	defer m.m.Unlock()
	m.subscriptions, m.dirty = subscriptions, dirty
	m.pruneSubscribers()
}

func (m *streamingManager) publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if m == nil || m.getConn() == nil {
		return fmt.Errorf("MQTT connection not established")
	}
	return m.getConn().publish(ctx, topic, payload, qos, retain)
}

// matchTopicFilter reports whether topic matches filter per MQTT wildcard rules
// Supports single-level '+' and multi-level '#' (only at end or alone)
func matchTopicFilter(topic string, filter string) bool {
	if filter == topic {
		return true
	}
	tf := strings.Split(filter, "/")
	tt := strings.Split(topic, "/")
	for i := 0; i < len(tf); i++ {
		if i >= len(tt) {
			// topic shorter than filter
			if tf[i] == "#" && i == len(tf)-1 {
				return true
			}
			return false
		}
		switch tf[i] {
		case "+":
			// matches exactly one level
			continue
		case "#":
			// must be last element
			return i == len(tf)-1
		default:
			if tf[i] != tt[i] {
				return false
			}
		}
	}
	// All filter levels consumed; topic must also be fully consumed
	return len(tt) == len(tf)
}
