package mqtt

import (
	"context"
	"fmt"
	"sync"
)

// lastAttempt keeps the reason the latest connection attempt failed. Both
// Paho clients retry the first connection until Connect's context ends, so
// without it a wrong password, a refused client certificate and an unreachable
// broker would all come back as a bare context deadline.
type lastAttempt struct {
	mu  sync.Mutex
	err error
}

func (a *lastAttempt) record(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.err = err
}

// explain wraps err, the reason waiting ended, with the last attempt's
// failure. Both stay visible to errors.Is and errors.As.
func (a *lastAttempt) explain(err error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err == nil || err == nil {
		return err
	}
	return fmt.Errorf("%w; last attempt: %w", err, a.err)
}

// ProtocolVersion selects the MQTT wire protocol used to talk to the broker.
// The numeric values are the protocol levels the wire format itself uses, so
// they can be compared directly against what a broker reports.
type ProtocolVersion int

const (
	// V5 is MQTT 5.0. It is the default: every existing caller connects
	// against mosquitto or another v5-capable broker today, and switching
	// the default would change their behaviour without them asking for it.
	V5 ProtocolVersion = 5
	// V311 is MQTT 3.1.1. NATS's MQTT gateway understands only protocol
	// level 4 and rejects a v5 CONNECT outright (mqttConnAckRCUnacceptableProtocolVersion),
	// so a caller that needs to reach NATS must opt into this explicitly.
	V311 ProtocolVersion = 4
)

// WithProtocolVersion selects the MQTT wire protocol to connect with.
// Without it, a client speaks V5. Passing V311 switches the connection to
// MQTT 3.1.1, which trades away v5-only features -- see brokerConn's two
// implementations for what that costs.
func WithProtocolVersion(v ProtocolVersion) Option {
	return func(c *Client) {
		c.protocolVersion = v
	}
}

// brokerConn is the version-specific half of a connection: the wire protocol
// and nothing else. The subscription registry, callback dispatch and ctx/stop
// lifecycle live in streamingManager, which both implementations share -- a
// device or controller built against Client never needs to know which one is
// underneath.
type brokerConn interface {
	// connect brings the connection up. lifetime owns the connection (its
	// cancellation ends it); dialCtx bounds only waiting for the first CONNACK.
	connect(lifetime, dialCtx context.Context) error
	publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error
	subscribe(ctx context.Context, topics []string) error
	unsubscribe(ctx context.Context, topics []string) error
	disconnect(ctx context.Context) error
}
