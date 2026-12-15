package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	ha "github.com/taumatix/homeassistant-go"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// WSError is an error returned by the Home Assistant WebSocket API.
type WSError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *WSError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// WSEvent is an event delivered to a WebSocket event subscription.
type WSEvent struct {
	EventType string          `json:"event_type"`
	Data      json.RawMessage `json:"data"`
	Origin    string          `json:"origin"`
	TimeFired ha.TimeString   `json:"time_fired"`
	Context   StateContext    `json:"context"`
}

// StateChangedEventData is the payload of state_changed events.
type StateChangedEventData struct {
	EntityID string      `json:"entity_id"`
	OldState *StateEntry `json:"old_state"`
	NewState *StateEntry `json:"new_state"`
}

// StateChanged decodes the event payload as a state_changed event.
func (e *WSEvent) StateChanged() (*StateChangedEventData, error) {
	if e.EventType != "state_changed" {
		return nil, fmt.Errorf("event type is %q, not state_changed", e.EventType)
	}
	data := &StateChangedEventData{}
	if err := json.Unmarshal(e.Data, data); err != nil {
		return nil, err
	}
	return data, nil
}

// WSEventCallback receives events for a WebSocket event subscription.
type WSEventCallback func(event WSEvent)

// WSSubscription identifies an active WebSocket event subscription.
type WSSubscription struct {
	ID int64
}

type wsEnvelope struct {
	ID      int64           `json:"id,omitempty"`
	Type    string          `json:"type"`
	Success *bool           `json:"success,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *WSError        `json:"error,omitempty"`
	Event   json.RawMessage `json:"event,omitempty"`

	// auth handshake fields
	HAVersion string `json:"ha_version,omitempty"`
	Message   string `json:"message,omitempty"`
}

// WSConn is an authenticated connection to the Home Assistant WebSocket API.
type WSConn struct {
	conn      *websocket.Conn
	haVersion string

	writeMutex sync.Mutex

	mutex         sync.Mutex
	nextID        int64
	pending       map[int64]chan wsEnvelope
	subscriptions map[int64]WSEventCallback
	closed        bool
	closeErr      error

	done chan struct{}

	// endCounted is set by Client.connectionEnded once it has counted the subscriptions on this
	// connection. Guarded by Client.watchM.
	endCounted bool
}

// HAVersion returns the Home Assistant version reported during the handshake.
func (c *WSConn) HAVersion() string {
	return c.haVersion
}

// WebSocketURL returns the WebSocket API URL derived from the client base URL.
func (c *Client) WebSocketURL() string {
	url := c.baseURL
	url = strings.Replace(url, "https://", "wss://", 1)
	url = strings.Replace(url, "http://", "ws://", 1)
	return url + "/api/websocket"
}

// ConnectWebSocket dials the Home Assistant WebSocket API and performs the
// authentication handshake with the client auth token.
func (c *Client) ConnectWebSocket(ctx context.Context) (*WSConn, error) {
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, c.WebSocketURL(), nil)
	if err != nil {
		return nil, fmt.Errorf("dialing %s: %w", c.WebSocketURL(), err)
	}
	if resp != nil && resp.Body != nil {
		// The dialer has already consumed the HTTP upgrade response; a
		// close error here is not actionable and must not fail an
		// otherwise successful connection.
		_ = resp.Body.Close()
	}

	// auth_required -> auth -> auth_ok / auth_invalid
	var required wsEnvelope
	if err := conn.ReadJSON(&required); err != nil {
		return nil, closeConn(conn, fmt.Errorf("reading auth_required: %w", err))
	}
	if required.Type != "auth_required" {
		return nil, closeConn(conn, fmt.Errorf("unexpected handshake message type %q", required.Type))
	}
	if err := conn.WriteJSON(map[string]string{"type": "auth", "access_token": c.authToken}); err != nil {
		return nil, closeConn(conn, fmt.Errorf("sending auth: %w", err))
	}
	var result wsEnvelope
	if err := conn.ReadJSON(&result); err != nil {
		return nil, closeConn(conn, fmt.Errorf("reading auth result: %w", err))
	}
	if result.Type != "auth_ok" {
		return nil, closeConn(conn, fmt.Errorf("authentication failed (%s): %s", result.Type, result.Message))
	}

	ws := &WSConn{
		conn:          conn,
		haVersion:     result.HAVersion,
		pending:       map[int64]chan wsEnvelope{},
		subscriptions: map[int64]WSEventCallback{},
		done:          make(chan struct{}),
	}
	go ws.readLoop()
	if c.keepAliveInterval > 0 {
		go ws.keepAlive(c.keepAliveInterval, c.keepAliveTimeout)
	}
	return ws, nil
}

const (
	defaultKeepAliveInterval = 30 * time.Second
	defaultKeepAliveTimeout  = 10 * time.Second
)

// keepAlive pings every interval and closes the connection when an answer takes longer than
// timeout, which ends readLoop and so Done.
func (c *WSConn) keepAlive(interval, timeout time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		err := c.Ping(ctx)
		cancel()
		if err != nil {
			select {
			case <-c.done:
			default:
				_ = c.conn.Close()
			}
			return
		}
	}
}

// closeConn closes conn and joins its close error (if any) with err, so a
// failed cleanup is never silently dropped.
func closeConn(conn *websocket.Conn, err error) error {
	if cerr := conn.Close(); cerr != nil {
		return errors.Join(err, cerr)
	}
	return err
}

// Close terminates the connection. Pending calls fail and event callbacks stop
// being invoked.
func (c *WSConn) Close() error {
	err := c.conn.Close()
	<-c.done
	return err
}

// Done is closed once the connection terminates.
func (c *WSConn) Done() <-chan struct{} {
	return c.done
}

func (c *WSConn) readLoop() {
	defer close(c.done)
	for {
		var envelope wsEnvelope
		if err := c.conn.ReadJSON(&envelope); err != nil {
			c.fail(err)
			return
		}
		switch envelope.Type {
		case "result", "pong":
			c.mutex.Lock()
			pending, ok := c.pending[envelope.ID]
			delete(c.pending, envelope.ID)
			c.mutex.Unlock()
			if ok {
				pending <- envelope
			}
		case "event":
			c.mutex.Lock()
			callback, ok := c.subscriptions[envelope.ID]
			c.mutex.Unlock()
			if ok {
				event := WSEvent{}
				if err := json.Unmarshal(envelope.Event, &event); err == nil {
					callback(event)
				}
			}
		}
	}
}

func (c *WSConn) fail(err error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.closed = true
	c.closeErr = err
	for id, pending := range c.pending {
		close(pending)
		delete(c.pending, id)
	}
}

// Call sends a command and waits for its result. An automatically allocated
// message id is merged into payload. Most callers should use the typed
// helpers (SubscribeEvents, CallService, GetStates, Ping) instead.
func (c *WSConn) Call(ctx context.Context, messageType string, payload map[string]any) (json.RawMessage, error) {
	envelope, err := c.call(ctx, messageType, payload)
	if err != nil {
		return nil, err
	}
	return envelope.Result, nil
}

// allocate reserves a message id and its result channel.
func (c *WSConn) allocate() (int64, chan wsEnvelope, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.closed {
		return 0, nil, fmt.Errorf("connection closed: %w", c.closeErr)
	}
	c.nextID++
	id := c.nextID
	pending := make(chan wsEnvelope, 1)
	c.pending[id] = pending
	return id, pending, nil
}

func (c *WSConn) call(ctx context.Context, messageType string, payload map[string]any) (*wsEnvelope, error) {
	id, pending, err := c.allocate()
	if err != nil {
		return nil, err
	}
	return c.send(ctx, id, pending, messageType, payload)
}

func (c *WSConn) send(ctx context.Context, id int64, pending chan wsEnvelope, messageType string, payload map[string]any) (*wsEnvelope, error) {
	message := map[string]any{"id": id, "type": messageType}
	for key, value := range payload {
		message[key] = value
	}

	c.writeMutex.Lock()
	err := c.conn.WriteJSON(message)
	c.writeMutex.Unlock()
	if err != nil {
		c.mutex.Lock()
		delete(c.pending, id)
		c.mutex.Unlock()
		return nil, err
	}

	select {
	case envelope, ok := <-pending:
		if !ok {
			return nil, fmt.Errorf("connection closed: %w", c.closeErr)
		}
		if envelope.Success != nil && !*envelope.Success {
			if envelope.Error != nil {
				return nil, envelope.Error
			}
			return nil, fmt.Errorf("command %s failed", messageType)
		}
		return &envelope, nil
	case <-ctx.Done():
		c.mutex.Lock()
		delete(c.pending, id)
		c.mutex.Unlock()
		return nil, ctx.Err()
	}
}

// Ping sends a ping and waits for the pong.
func (c *WSConn) Ping(ctx context.Context) error {
	_, err := c.call(ctx, "ping", nil)
	return err
}

// SubscribeEvents subscribes to events of the given type (empty subscribes to
// all events) and invokes callback for each received event.
func (c *WSConn) SubscribeEvents(ctx context.Context, eventType string, callback WSEventCallback) (*WSSubscription, error) {
	if callback == nil {
		return nil, fmt.Errorf("callback must not be nil")
	}
	payload := map[string]any{}
	if eventType != "" {
		payload["event_type"] = eventType
	}

	id, pending, err := c.allocate()
	if err != nil {
		return nil, err
	}

	// Register the callback before sending the command so no event delivered
	// right after the result can be missed.
	c.mutex.Lock()
	c.subscriptions[id] = callback
	c.mutex.Unlock()

	if _, err := c.send(ctx, id, pending, "subscribe_events", payload); err != nil {
		c.mutex.Lock()
		delete(c.subscriptions, id)
		c.mutex.Unlock()
		return nil, err
	}
	return &WSSubscription{ID: id}, nil
}

// UnsubscribeEvents cancels an event subscription.
func (c *WSConn) UnsubscribeEvents(ctx context.Context, subscription *WSSubscription) error {
	if subscription == nil {
		return fmt.Errorf("subscription must not be nil")
	}
	_, err := c.call(ctx, "unsubscribe_events", map[string]any{"subscription": subscription.ID})
	c.mutex.Lock()
	delete(c.subscriptions, subscription.ID)
	c.mutex.Unlock()
	return err
}

// GetStates returns all entity states over the WebSocket API.
func (c *WSConn) GetStates(ctx context.Context) ([]StateEntry, error) {
	result, err := c.Call(ctx, "get_states", nil)
	if err != nil {
		return nil, err
	}
	states := []StateEntry{}
	if err := json.Unmarshal(result, &states); err != nil {
		return nil, err
	}
	return states, nil
}

// WSTarget selects the entities a service call applies to.
type WSTarget struct {
	EntityID []string `json:"entity_id,omitempty"`
	DeviceID []string `json:"device_id,omitempty"`
	AreaID   []string `json:"area_id,omitempty"`
}

// CallService calls a service over the WebSocket API.
func (c *WSConn) CallService(ctx context.Context, domain string, service string, serviceData any, target *WSTarget) (json.RawMessage, error) {
	payload := map[string]any{
		"domain":  domain,
		"service": service,
	}
	if serviceData != nil {
		payload["service_data"] = serviceData
	}
	if target != nil {
		payload["target"] = target
	}
	return c.Call(ctx, "call_service", payload)
}
