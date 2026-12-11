package mqtt

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/entity"
)

// Client is the MQTT entity.Transport: entities are those announced through
// MQTT discovery, commands are publishes to their command topics and watching
// follows their state topics.
var _ entity.Transport = (*Client)(nil)

// Entity returns the link to a discovered entity, identified by its discovery
// object path ("object_id" or "node_id/object_id") or its unique id.
func (c *Client) Entity(domain *entity.Description, id string) entity.Link {
	return &link{c: c, domain: domain, id: id}
}

// EntityIDs lists the object paths of the domain's discovered entities. The
// first call waits for the retained discovery configs to settle.
func (c *Client) EntityIDs(ctx context.Context, domain *entity.Description) ([]string, error) {
	r, err := c.discovery(ctx, domain.Domain)
	if err != nil {
		return nil, err
	}
	waitQuiet(ctx, r.currentVersion, discoveryQuietWindow, discoveryMaxWait)
	return r.ids(domain.Domain), nil
}

type link struct {
	c      *Client
	domain *entity.Description
	id     string

	m       sync.Mutex
	tracker *stateTracker
}

func (l *link) ID() string { return l.id }

func (l *link) config(ctx context.Context) (entity.Config, error) {
	return l.c.discoveredConfig(ctx, l.domain.Domain, l.id)
}

func (l *link) Execute(ctx context.Context, command entity.Command) error {
	if len(command.Publishes) == 0 {
		return ha.ErrNotSupportedOverMQTT
	}
	config, err := l.config(ctx)
	if err != nil {
		return err
	}
	for _, publish := range command.Publishes {
		if err := l.publish(ctx, config, command.Name, publish); err != nil {
			return err
		}
	}
	return nil
}

// publish sends one command message. Topics configured with a command template
// are rejected: templates are rendered by Home Assistant, not by devices, so a
// raw payload would not match what the device expects.
func (l *link) publish(ctx context.Context, config entity.Config, command string, publish entity.Publish) error {
	name := orDefault(publish.Name, command)
	topic, _ := config.String(publish.TopicKey)
	if topic == "" {
		return fmt.Errorf("%s %q: no %s command topic configured", l.domain.Domain, l.id, name)
	}
	template, _ := config.String(publish.TemplateKey)
	if off, _ := config.String("command_off_template"); off != "" && publish.PayloadKey == "payload_off" {
		template = off
	}
	if template != "" {
		return fmt.Errorf("%s %q: %s uses a command template, which cannot be rendered over MQTT; use the HTTP client instead", l.domain.Domain, l.id, name)
	}
	payload := publish.Payload
	if publish.PayloadKey != "" && config[publish.PayloadKey] != nil {
		// A configured payload is never replaced by the default.
		configured, ok := config.String(publish.PayloadKey)
		if !ok {
			return fmt.Errorf("%s %q: %s: the configured %s is not a string", l.domain.Domain, l.id, name, publish.PayloadKey)
		}
		payload = configured
	}
	return l.c.Publish(ctx, topic, []byte(payload), 1, false)
}

// ReportDeliveryError makes the link an entity.DeliveryReporter: the error goes
// to the client's logger and WithOnError.
func (l *link) ReportDeliveryError(err error) {
	l.c.reportError("mqtt: state change not delivered", fmt.Errorf("%s %q: %w", l.domain.Domain, l.id, err))
}

func (l *link) Snapshot(ctx context.Context) (*entity.Snapshot, error) {
	tracker, err := l.ensureTracker(ctx)
	if err != nil {
		return nil, err
	}
	tracker.settle(ctx)
	return tracker.snapshot(), nil
}

func (l *link) Watch(ctx context.Context, fn func(old, new *entity.Snapshot)) (ha.Unsubscribe, error) {
	tracker, err := l.ensureTracker(ctx)
	if err != nil {
		return nil, err
	}
	remove := tracker.addCallback(uuid.New().String(), fn)
	return func(context.Context) error {
		remove()
		return nil
	}, nil
}

// ensureTracker binds the link, once, to the state tracker of its entity.
func (l *link) ensureTracker(ctx context.Context) (*stateTracker, error) {
	config, err := l.config(ctx)
	if err != nil {
		return nil, err
	}
	l.m.Lock()
	defer l.m.Unlock()
	if l.tracker != nil {
		return l.tracker, nil
	}
	snapshot, unreadable := initialSnapshot(l.domain, l.id, config)
	tracker, err := l.c.trackers.entity(trackerKey{l.domain, l.id}).follow(ctx, l.c, trackerBinding{
		config: config, seeded: snapshot, unreadable: unreadable, topics: stateTopics(l.domain, config),
	})
	if err != nil {
		return nil, err
	}
	l.tracker = tracker
	return tracker, nil
}

// initialSnapshot seeds a snapshot with the static capabilities declared in
// the discovery config. It also returns the set options which cannot be read as
// their attribute's type and are left out.
func initialSnapshot(domain *entity.Description, id string, config entity.Config) (entity.Snapshot, []string) {
	attributes := map[string]any{}
	unreadable := []string{}
	for _, seed := range domain.MQTT.Seeds {
		if value, ok := seed.Value(config); ok {
			attributes[seed.Attribute] = value
		} else if config[seed.ConfigKey] != nil {
			unreadable = append(unreadable, seed.ConfigKey)
		}
	}
	return entity.Snapshot{EntityID: id, State: "unknown", Attributes: attributes}, unreadable
}

// boundTopic is a state topic resolved against one discovery config.
type boundTopic struct {
	// key is the option naming the topic.
	key, topic string
	decode     entity.Decoder
}

// stateTopics resolves the domain's state topics against a config. Topics
// configured with a template (including the config-wide value_template) are
// skipped: templates are rendered by Home Assistant and cannot be evaluated
// here.
func stateTopics(domain *entity.Description, config entity.Config) []boundTopic {
	bound := []boundTopic{}
	for _, state := range domain.MQTT.Topics {
		topic, _ := config.String(state.TopicKey)
		if topic == "" {
			continue
		}
		template, configured := config.String(state.TemplateKey)
		if !configured && domain.MQTT.ValueTemplate {
			template, _ = config.String("value_template")
		}
		if template != "" {
			continue
		}
		bound = append(bound, boundTopic{key: state.TopicKey, topic: topic, decode: state.Decode})
	}
	return bound
}
