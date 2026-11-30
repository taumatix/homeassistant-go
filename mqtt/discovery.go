package mqtt

import (
	"context"
	"fmt"
	"time"

	"github.com/taumatix/homeassistant-go/entity"
)

const (
	// DefaultDiscoveryPrefix is the Home Assistant default MQTT discovery prefix.
	DefaultDiscoveryPrefix = "homeassistant"

	// discoveryQuietWindow is how long the discovery and state registries must
	// stay unchanged before their content is considered settled. Retained
	// messages arrive in a burst right after subscribing; a quiet window keeps
	// waiting while that burst is still flowing.
	discoveryQuietWindow = 300 * time.Millisecond
	// discoveryMaxWait bounds the total time spent waiting for retained
	// messages to settle.
	discoveryMaxWait = 2 * time.Second
)

// DiscoveryPrefix returns the configured MQTT discovery prefix, defaulting to
// "homeassistant".
func (c *Client) DiscoveryPrefix() string {
	if prefix := c.settings.get().DiscoveryPrefix; prefix != "" {
		return prefix
	}
	return DefaultDiscoveryPrefix
}

func (c *Client) connected() error {
	if c.streaming.Load() == nil {
		return fmt.Errorf("MQTT connection not established")
	}
	return nil
}

// discovery returns the client's discovery store, subscribed to the discovery
// config topics of one component. Components announced in device payloads
// come from the device topics, subscribed along with the first component. A
// filter whose subscription failed is tried again on the next use.
func (c *Client) discovery(ctx context.Context, component string) (*discoveryStore, error) {
	if err := c.connected(); err != nil {
		return nil, err
	}
	s := &c.discoveries
	s.subscribing.Lock()
	defer s.subscribing.Unlock()
	prefix := c.DiscoveryPrefix()
	for _, name := range []string{component, deviceTopic} {
		for _, levels := range []string{"/+/config", "/+/+/config"} {
			filter := prefix + "/" + name + levels
			if s.subscribed[filter] {
				continue
			}
			if _, err := c.subscribeInline(ctx, filter, func(message Message) error {
				return s.handle(prefix, message)
			}); err != nil {
				return nil, err
			}
			if s.subscribed == nil {
				s.subscribed = map[string]bool{}
			}
			s.subscribed[filter] = true
		}
	}
	return s, nil
}

// discoveredConfig resolves the discovery config of one entity, waiting for
// retained discovery messages when it is not known yet.
func (c *Client) discoveredConfig(ctx context.Context, component, id string) (entity.Config, error) {
	r, err := c.discovery(ctx, component)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(discoveryMaxWait)
	for {
		if config := r.lookup(component, id); config != nil {
			return config, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%s %q not discovered", component, id)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// waitQuiet waits until version stops changing for one quiet window, bounded
// by max and by ctx cancellation.
func waitQuiet(ctx context.Context, version func() uint64, quiet, max time.Duration) {
	deadline := time.Now().Add(max)
	last := version()
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return
		}
		if quiet < remaining {
			remaining = quiet
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(remaining):
		}
		current := version()
		if current == last {
			return
		}
		last = current
	}
}
