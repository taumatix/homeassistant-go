package mqtt

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultTopicRoot is the first segment of every state, availability and
	// command topic the generated devices build.
	DefaultTopicRoot = "homeassistant-go"
	// DefaultSubscribeTimeout bounds how long Subscribe waits for the SUBACK.
	DefaultSubscribeTimeout = 10 * time.Second
	// DefaultStateQoS and DefaultStateRetain are what state is published with
	// unless a setting or a per-call option says otherwise.
	DefaultStateQoS    byte = 1
	DefaultStateRetain      = true
)

// Settings is a snapshot of the Client's live settings: the values read on
// every use, which can therefore be changed while the client runs through its
// goroutine-safe setters (SetLogger, SetOnError, SetDiscoveryPrefix,
// SetStateQoS, SetStateRetain, SetSubscribeTimeout, SetTopicRoot).
//
// What a connection is built from -- broker, credentials, protocol version,
// client id, will -- is not here: it is fixed when Connect runs and is only an
// option.
type Settings struct {
	// Logger receives diagnostics; never nil in a snapshot.
	Logger *slog.Logger
	// OnError receives failures that have no caller to return to; may be nil.
	OnError func(error)
	// OnDrop is told of messages Subscribe discards; may be nil.
	OnDrop func(Drop)
	// DiscoveryPrefix is the Home Assistant discovery prefix.
	DiscoveryPrefix string
	// StateQoS and StateRetain are the defaults state is published with.
	StateQoS    byte
	StateRetain bool
	// SubscribeTimeout bounds the SUBACK wait of Subscribe.
	SubscribeTimeout time.Duration
	// TopicRoot is the first segment of device state, availability and command topics.
	TopicRoot string
}

// settingsStore holds the live settings behind one lock, so a reader always
// sees a consistent set and nothing is cached or derived at write time.
type settingsStore struct {
	mu sync.RWMutex
	s  Settings
}

func newSettingsStore() *settingsStore {
	return &settingsStore{s: Settings{
		Logger:           slog.New(slog.DiscardHandler),
		StateQoS:         DefaultStateQoS,
		StateRetain:      DefaultStateRetain,
		SubscribeTimeout: DefaultSubscribeTimeout,
		TopicRoot:        DefaultTopicRoot,
	}}
}

func (st *settingsStore) get() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.s
}

func (st *settingsStore) update(fn func(*Settings)) {
	st.mu.Lock()
	defer st.mu.Unlock()
	fn(&st.s)
}

// Settings returns a snapshot of the live settings.
func (c *Client) Settings() Settings { return c.settings.get() }

// SetLogger replaces the diagnostics logger; nil is ignored. Safe to call
// while connected: connections log through whatever is current.
func (c *Client) SetLogger(logger *slog.Logger) {
	if logger == nil {
		return
	}
	c.settings.update(func(s *Settings) { s.Logger = logger })
}

// SetOnError replaces the WithOnError callback; nil removes it.
func (c *Client) SetOnError(fn func(error)) {
	c.settings.update(func(s *Settings) { s.OnError = fn })
}

// SetOnDrop replaces the WithOnDrop callback; nil removes it.
func (c *Client) SetOnDrop(fn func(Drop)) {
	c.settings.update(func(s *Settings) { s.OnDrop = fn })
}

// SetDiscoveryPrefix changes the discovery prefix used from now on; a trailing
// slash is trimmed, empty restores "homeassistant". Entities already announced
// stay under the old prefix.
func (c *Client) SetDiscoveryPrefix(prefix string) {
	c.settings.update(func(s *Settings) { s.DiscoveryPrefix = strings.TrimSuffix(prefix, "/") })
}

// SetStateQoS changes the QoS state is published with by default (0, 1 or 2;
// other values are ignored).
func (c *Client) SetStateQoS(qos byte) {
	if qos > 2 {
		return
	}
	c.settings.update(func(s *Settings) { s.StateQoS = qos })
}

// SetStateRetain changes whether state is published retained by default.
func (c *Client) SetStateRetain(retain bool) {
	c.settings.update(func(s *Settings) { s.StateRetain = retain })
}

// SetSubscribeTimeout changes the Subscribe SUBACK timeout; d <= 0 restores
// DefaultSubscribeTimeout.
func (c *Client) SetSubscribeTimeout(d time.Duration) {
	if d <= 0 {
		d = DefaultSubscribeTimeout
	}
	c.settings.update(func(s *Settings) { s.SubscribeTimeout = d })
}

// SetTopicRoot changes the root used by TopicRoot and BaseTopic; surrounding
// slashes are trimmed and empty restores DefaultTopicRoot.
func (c *Client) SetTopicRoot(root string) {
	root = strings.Trim(root, "/")
	if root == "" {
		root = DefaultTopicRoot
	}
	c.settings.update(func(s *Settings) { s.TopicRoot = root })
}

// liveHandler is the slog.Handler every connection logs through: it resolves
// the client's current logger on each record, so SetLogger takes effect on a
// connection that is already up.
type liveHandler struct {
	store *settingsStore
	// ops replays the WithAttrs/WithGroup calls on the current logger's handler.
	ops []func(slog.Handler) slog.Handler
}

func (h *liveHandler) current() slog.Handler {
	handler := h.store.get().Logger.Handler()
	for _, op := range h.ops {
		handler = op(handler)
	}
	return handler
}

func (h *liveHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.current().Enabled(ctx, l)
}

func (h *liveHandler) Handle(ctx context.Context, r slog.Record) error {
	return h.current().Handle(ctx, r)
}

func (h *liveHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	ops := append(append([]func(slog.Handler) slog.Handler{}, h.ops...),
		func(next slog.Handler) slog.Handler { return next.WithAttrs(attrs) })
	return &liveHandler{store: h.store, ops: ops}
}

func (h *liveHandler) WithGroup(name string) slog.Handler {
	ops := append(append([]func(slog.Handler) slog.Handler{}, h.ops...),
		func(next slog.Handler) slog.Handler { return next.WithGroup(name) })
	return &liveHandler{store: h.store, ops: ops}
}

// WithStateQoS sets the initial default QoS (0, 1 or 2) for published state.
// Default 1.
func WithStateQoS(qos byte) Option { return func(c *Client) { c.SetStateQoS(qos) } }

// WithStateRetain sets the initial default retain flag for published state.
// Default true.
func WithStateRetain(retain bool) Option { return func(c *Client) { c.SetStateRetain(retain) } }

// WithSubscribeTimeout sets the initial bound on the SUBACK wait of Subscribe.
// Default DefaultSubscribeTimeout.
func WithSubscribeTimeout(d time.Duration) Option {
	return func(c *Client) { c.SetSubscribeTimeout(d) }
}

// WithTopicRoot sets the initial topic root. Default DefaultTopicRoot.
func WithTopicRoot(root string) Option { return func(c *Client) { c.SetTopicRoot(root) } }
