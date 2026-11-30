package mqtt

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	ha "github.com/taumatix/homeassistant-go"
)

// Device is an entity served by this process: announced through MQTT
// discovery, receiving commands and reporting state. The domain packages embed
// it in their typed Device; use Announce directly to serve a domain or an
// option they do not cover.
type Device struct {
	c    *Client
	ref  ha.ObjectRef
	spec DeviceSpec

	// mu guards subscriptions: Close may race Announce and each other.
	mu            sync.Mutex
	subscriptions []*Subscription
}

// DeviceSpec is what Announce needs to know about a device besides its
// discovery config. It must agree with that config.
type DeviceSpec struct {
	// AvailabilityTopic is the config's availability topic, "" for none.
	AvailabilityTopic string
	// PayloadAvailable and PayloadNotAvailable are what ReportAvailability
	// publishes; empty means the Default* values.
	PayloadAvailable    string
	PayloadNotAvailable string
	// Commands are the command topics to serve.
	Commands []CommandRoute
	// StateTopics are the retained state topics Delete clears; empty entries
	// are skipped.
	StateTopics []string
}

// CommandRoute serves one command topic. An empty Topic (a feature that is not
// enabled) is skipped. Routes of one topic (a lock's actions) each get every
// payload, in the order they are listed, and the messages of a topic are
// handled one at a time, in the order they arrive; different topics do not
// wait for each other. An error from Handle goes to the client's error path
// (WithLogger, WithOnError), not back to Home Assistant.
type CommandRoute struct {
	Topic string
	// Handle receives each payload; ctx is cancelled when the client closes.
	Handle func(ctx context.Context, payload string) error
}

// DeviceRef checks that the client can serve a device and returns its
// discovery reference. objectID may carry one "node_id/" prefix.
func (c *Client) DeviceRef(component, objectID string) (ha.ObjectRef, error) {
	ref := ha.ObjectRef{Component: component, ObjectID: objectID}
	if node, object, ok := strings.Cut(objectID, "/"); ok {
		ref.NodeID = node
		ref.ObjectID = object
	}
	if err := c.connected(); err != nil {
		return ref, err
	}
	_, err := ref.ConfigTopic(c.DiscoveryPrefix())
	return ref, err
}

// Announce serves the command topics, publishes the discovery config and
// reports the device online, in that order, so that no command Home Assistant
// sends on discovering it is lost. The client must be connected.
func (c *Client) Announce(ctx context.Context, ref ha.ObjectRef, config ha.MQTTDiscoverySchema, spec DeviceSpec) (*Device, error) {
	if err := c.connected(); err != nil {
		return nil, err
	}
	d := &Device{c: c, ref: ref, spec: spec}
	if err := d.announce(ctx, config); err != nil {
		return nil, errors.Join(err, d.unsubscribe(ctx))
	}
	return d, nil
}

func (d *Device) announce(ctx context.Context, config ha.MQTTDiscoverySchema) error {
	for _, topic := range commandTopics(d.spec.Commands) {
		if err := d.serve(ctx, topic); err != nil {
			return err
		}
	}
	if err := d.c.PublishDiscovery(ctx, d.ref, config, d.c.DiscoveryPrefix()); err != nil {
		return err
	}
	return d.ReportAvailability(ctx, true)
}

// topicRoutes are the routes serving one command topic.
type topicRoutes struct {
	topic  string
	routes []CommandRoute
}

// commandTopics groups the routes by their topic, keeping the order of both.
func commandTopics(routes []CommandRoute) []topicRoutes {
	topics := []topicRoutes{}
	for _, route := range routes {
		if route.Topic == "" {
			continue
		}
		i := slices.IndexFunc(topics, func(t topicRoutes) bool { return t.topic == route.Topic })
		if i < 0 {
			i, topics = len(topics), append(topics, topicRoutes{topic: route.Topic})
		}
		topics[i].routes = append(topics[i].routes, route)
	}
	return topics
}

// serve subscribes to a command topic once. A subscription has a queue of its
// own, so with one per route the actions sharing a topic (lock and unlock)
// would run at the same time and out of order.
func (d *Device) serve(ctx context.Context, commands topicRoutes) error {
	subscription, err := d.c.Subscribe(ctx, commands.topic, func(message Message) error {
		for _, route := range commands.routes {
			if err := route.Handle(d.c.closeContext(), string(message.Payload)); err != nil {
				d.c.reportError("mqtt: command callback failed",
					fmt.Errorf("%s %q command on %q: %w", d.ref.Component, d.ref.ObjectID, commands.topic, err))
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.subscriptions = append(d.subscriptions, subscription)
	return nil
}

// ObjectRef returns the discovery reference of the entity.
func (d *Device) ObjectRef() ha.ObjectRef { return d.ref }

// Report publishes a payload to one of the device's state topics, with the
// client's state QoS and retain defaults unless opts override them. name says
// what is reported, for the error when the topic is not configured.
func (d *Device) Report(ctx context.Context, name, topic, payload string, opts ...StateOption) error {
	if topic == "" {
		return fmt.Errorf("%s %q: no %s state topic configured", d.ref.Component, d.ref.ObjectID, name)
	}
	return d.c.PublishState(ctx, topic, []byte(payload), opts...)
}

// ReportAvailability reports the entity as online or offline, using the
// entity's PayloadAvailable / PayloadNotAvailable when it has them. Like
// state it is published with the client's state QoS and retain defaults
// unless opts override them.
func (d *Device) ReportAvailability(ctx context.Context, online bool, opts ...StateOption) error {
	payload := OnOff(online,
		orDefault(d.spec.PayloadAvailable, DefaultPayloadAvailable),
		orDefault(d.spec.PayloadNotAvailable, DefaultPayloadNotAvailable))
	return d.Report(ctx, "availability", d.spec.AvailabilityTopic, payload, opts...)
}

// unsubscribe tears down every command subscription, joining any Unsubscribe
// errors instead of dropping them so callers can still report teardown
// failures.
func (d *Device) unsubscribe(ctx context.Context) error {
	d.mu.Lock()
	subscriptions := d.subscriptions
	d.subscriptions = nil
	d.mu.Unlock()
	var errs []error
	for _, subscription := range subscriptions {
		if err := d.c.Unsubscribe(ctx, subscription); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Close stops serving the entity: it reports the entity offline and stops
// listening for commands. The discovery config stays on the broker so the
// entity reappears when served again; use Delete to remove it entirely.
func (d *Device) Close(ctx context.Context) error {
	availErr := d.ReportAvailability(ctx, false)
	unsubErr := d.unsubscribe(ctx)
	return errors.Join(availErr, unsubErr)
}

// Delete removes the entity from Home Assistant: it stops serving it and
// clears the retained discovery config, state and availability topics.
func (d *Device) Delete(ctx context.Context) error {
	unsubErr := d.unsubscribe(ctx)
	configTopic, err := d.ref.ConfigTopic(d.c.DiscoveryPrefix())
	if err != nil {
		return errors.Join(unsubErr, err)
	}
	topics := append([]string{configTopic}, d.spec.StateTopics...)
	for _, topic := range append(topics, d.spec.AvailabilityTopic) {
		if topic == "" {
			continue
		}
		if err := d.c.Publish(ctx, topic, nil, 1, true); err != nil {
			return errors.Join(unsubErr, err)
		}
	}
	return unsubErr
}

// closeContext returns a context that is cancelled when the client closes
// (Close, or the context given to Connect ending). Command callbacks receive
// it. A client that is not connected yields an already cancelled context.
func (c *Client) closeContext() context.Context {
	if m := c.streaming.Load(); m != nil {
		return m.ctx
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// reportError sends a failure that has no caller to return it to (a command
// callback that failed, a state change that does not decode) to the logger and
// to WithOnError, as the client does for a failed resubscribe.
func (c *Client) reportError(message string, err error) {
	st := c.settings.get()
	st.Logger.Warn(message, "error", err)
	if st.OnError != nil {
		go st.OnError(err)
	}
}
