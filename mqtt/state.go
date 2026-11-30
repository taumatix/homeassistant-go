package mqtt

import (
	"context"
	"strings"

	ha "github.com/taumatix/homeassistant-go"
)

// Default availability payloads, the ones Home Assistant assumes when an
// entity's config does not name its own.
const (
	DefaultPayloadAvailable    = "online"
	DefaultPayloadNotAvailable = "offline"
)

// StateOption overrides, for one publish, a default taken from the client's
// Settings.
type StateOption func(*stateOptions)

type stateOptions struct {
	qos    byte
	retain bool
}

// StateQoSOf publishes at the given QoS (0, 1 or 2) instead of Settings.StateQoS.
func StateQoSOf(qos byte) StateOption { return func(o *stateOptions) { o.qos = qos } }

// StateRetained publishes with the given retain flag instead of
// Settings.StateRetain. A state that carries expire_after should not be
// retained: the broker would replay it long after it expired.
func StateRetained(retain bool) StateOption { return func(o *stateOptions) { o.retain = retain } }

func (c *Client) stateOptions(opts []StateOption) stateOptions {
	s := c.settings.get()
	o := stateOptions{qos: s.StateQoS, retain: s.StateRetain}
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// PublishState publishes a state payload with the client's state defaults
// (Settings.StateQoS, Settings.StateRetain) unless opts override them.
func (c *Client) PublishState(ctx context.Context, topic string, payload []byte, opts ...StateOption) error {
	o := c.stateOptions(opts)
	return c.Publish(ctx, topic, payload, o.qos, o.retain)
}

// TopicRoot returns the current first segment of device state, availability
// and command topics (Settings.TopicRoot).
func (c *Client) TopicRoot() string { return c.settings.get().TopicRoot }

// BaseTopic returns the topic prefix a device of ref's component and object
// would use for its state, availability and command topics:
// "<root>/<component>/<node>/<object>", or without the node segment when ref
// has none. It reads the live topic root, so it follows SetTopicRoot.
func (c *Client) BaseTopic(ref ha.ObjectRef) string {
	parts := []string{c.TopicRoot(), ref.Component}
	if ref.NodeID != "" {
		parts = append(parts, ref.NodeID)
	}
	parts = append(parts, ref.ObjectID)
	return strings.Join(parts, "/")
}
