package mqtt

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"sync"

	"github.com/taumatix/homeassistant-go/entity"
)

// stateTracker folds per-topic state messages into one snapshot and fans
// changes out to subscription callbacks.
type stateTracker struct {
	m          sync.Mutex
	seen       bool
	version    uint64
	settleOnce sync.Once
	// config is what the decoders read, state the snapshot so far.
	config    entity.Config
	state     entity.Snapshot
	callbacks map[string]func(old, new *entity.Snapshot)
}

func newStateTracker(config entity.Config, initial entity.Snapshot) *stateTracker {
	return &stateTracker{
		config:    config,
		state:     initial,
		callbacks: map[string]func(old, new *entity.Snapshot){},
	}
}

// reconfigure takes in a new config which keeps the state topics: what the
// topics said stays, and the seeded attributes are replaced.
func (t *stateTracker) reconfigure(config entity.Config, previous, seeded map[string]any) {
	t.m.Lock()
	defer t.m.Unlock()
	attributes := map[string]any{}
	maps.Copy(attributes, t.state.Attributes)
	for name := range previous {
		delete(attributes, name)
	}
	maps.Copy(attributes, seeded)
	t.config, t.state.Attributes = config, attributes
}

func (t *stateTracker) currentVersion() uint64 {
	t.m.Lock()
	defer t.m.Unlock()
	return t.version
}

// settle waits once for the initial burst of retained state messages.
func (t *stateTracker) settle(ctx context.Context) {
	t.settleOnce.Do(func() {
		waitQuiet(ctx, t.currentVersion, discoveryQuietWindow, discoveryMaxWait)
	})
}

// snapshot returns a copy of the current state.
func (t *stateTracker) snapshot() *entity.Snapshot {
	t.m.Lock()
	defer t.m.Unlock()
	state := t.state
	return &state
}

// addCallback registers a callback and returns its removal function.
func (t *stateTracker) addCallback(id string, callback func(old, new *entity.Snapshot)) func() {
	t.m.Lock()
	t.callbacks[id] = callback
	t.m.Unlock()
	return func() {
		t.m.Lock()
		delete(t.callbacks, id)
		t.m.Unlock()
	}
}

// subscribe wires every state topic to the client so incoming messages update
// the tracker. When one fails, those already made are taken back.
func (t *stateTracker) subscribe(ctx context.Context, c *Client, topics []boundTopic) error {
	made := []*Subscription{}
	for _, bound := range topics {
		subscription, err := c.Subscribe(ctx, bound.topic, func(message Message) error {
			t.apply(bound.decode, message)
			return nil
		})
		if err != nil {
			return errors.Join(err, c.release(ctx, made))
		}
		made = append(made, subscription)
	}
	return nil
}

// release unsubscribes after a failure, which may be that ctx ended.
func (c *Client) release(ctx context.Context, subscriptions []*Subscription) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.settings.get().SubscribeTimeout)
	defer cancel()
	failures := []error{}
	for _, subscription := range subscriptions {
		failures = append(failures, c.Unsubscribe(ctx, subscription))
	}
	return errors.Join(failures...)
}

// trackerStore shares one state tracker per entity among the links to it. A
// tracker's subscriptions are never released, and the broker sends a retained
// state only when its filter is first subscribed: a second tracker of the same
// topics would add to the first and learn nothing.
type trackerStore struct {
	m        sync.Mutex
	entities map[trackerKey]*trackedEntity
}

type trackerKey struct {
	domain *entity.Description
	id     string
}

type trackedEntity struct {
	// m is held while subscribing, so that links wait for each other.
	m       sync.Mutex
	tracker *stateTracker
	// binding is what the tracker was last configured with.
	binding trackerBinding
}

// trackerBinding is what one discovery config asks of a tracker.
type trackerBinding struct {
	config entity.Config
	// seeded are the attributes copied from the config, unreadable the options
	// which could not be, topics those followed.
	seeded     entity.Snapshot
	unreadable []string
	topics     []boundTopic
}

// sameTopics says both follow the same topics for the same options.
func (b trackerBinding) sameTopics(other trackerBinding) bool {
	return slices.EqualFunc(b.topics, other.topics, func(a, c boundTopic) bool {
		return a.key == c.key && a.topic == c.topic
	})
}

func (s *trackerStore) entity(key trackerKey) *trackedEntity {
	s.m.Lock()
	defer s.m.Unlock()
	if s.entities == nil {
		s.entities = map[trackerKey]*trackedEntity{}
	}
	if s.entities[key] == nil {
		s.entities[key] = &trackedEntity{}
	}
	return s.entities[key]
}

// follow returns the entity's tracker, configured as binding says. A config
// which keeps the topics keeps the tracker, and what it has heard. One which
// changes them starts another; the earlier one stays subscribed, since links
// taken before still read it.
func (e *trackedEntity) follow(ctx context.Context, c *Client, binding trackerBinding) (*stateTracker, error) {
	e.m.Lock()
	defer e.m.Unlock()
	switch {
	case e.tracker != nil && reflect.DeepEqual(e.binding.config, binding.config):
		return e.tracker, nil
	case e.tracker != nil && e.binding.sameTopics(binding):
		e.tracker.reconfigure(binding.config, e.binding.seeded.Attributes, binding.seeded.Attributes)
	default:
		tracker := newStateTracker(binding.config, binding.seeded)
		if err := tracker.subscribe(ctx, c, binding.topics); err != nil {
			return nil, err
		}
		e.tracker = tracker
	}
	e.binding = binding
	if len(binding.unreadable) > 0 {
		c.settings.get().Logger.Warn("mqtt: discovery options of the wrong type left out of the state",
			"entity", binding.seeded.EntityID, "options", binding.unreadable)
	}
	return e.tracker, nil
}

// apply updates the snapshot with an incoming state message. The previous
// snapshot is passed as old to the callbacks; old is nil for the first
// message ever seen. Shallow copies stay consistent because decoders never
// modify attributes in place.
func (t *stateTracker) apply(decode entity.Decoder, message Message) {
	t.m.Lock()
	var oldState *entity.Snapshot
	if t.seen {
		snapshot := t.state
		oldState = &snapshot
	}
	if decode != nil {
		decode(t.config, string(message.Payload), &t.state)
	}
	t.seen = true
	t.version++
	newState := t.state
	callbacks := make([]func(old, new *entity.Snapshot), 0, len(t.callbacks))
	for _, callback := range t.callbacks {
		callbacks = append(callbacks, callback)
	}
	t.m.Unlock()

	for _, callback := range callbacks {
		callback(oldState, &newState)
	}
}
