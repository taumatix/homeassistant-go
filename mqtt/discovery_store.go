package mqtt

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/taumatix/homeassistant-go/entity"
)

// deviceTopic is the component of device based discovery topics.
const deviceTopic = "device"

// discoveryID is what core's TOPIC_MATCHER (mqtt/discovery.py) accepts as a
// node or object id.
var discoveryID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// entityKey identifies a discovered entity. Its path is Home Assistant's
// discovery id with "/" between the parts: "object_id" or "node_id/object_id"
// for an entity announced alone, "<object_id>/<component id>" (with the topic's
// node_id between them, if any) for a component of a device payload.
type entityKey struct{ component, path string }

// claim holds what the discovery topics announce about one entity. As in core
// (_async_discovery_callback in mqtt/entity.py), the entity belongs to the
// topic that announced it first, until that topic removes or releases it.
type claim struct {
	owner string
	// configs maps each topic announcing the entity to its config. Only the
	// owner's counts. The others are kept because a migration's release and
	// new announcement arrive on different subscriptions, in either order.
	configs map[string]entity.Config
}

// discoveryStore mirrors the retained discovery configs the client has
// subscribed to, in their full form. It is one store for all components,
// because a device payload announces several and the broker sends a retained
// one only when its filter is first subscribed. Stored configs are never
// modified, so they are shared with readers.
type discoveryStore struct {
	// subscribing is held while subscribing, so that callers wait for each
	// other's SUBACK. The callbacks only take m.
	subscribing sync.Mutex
	subscribed  map[string]bool

	m       sync.Mutex
	version uint64
	claims  map[entityKey]*claim
}

func (s *discoveryStore) currentVersion() uint64 {
	s.m.Lock()
	defer s.m.Unlock()
	return s.version
}

// handle maintains the store from one retained config message. Payloads Home
// Assistant would ignore are ignored; one past this library's limits, which
// Home Assistant does not have, is the error.
func (s *discoveryStore) handle(prefix string, message Message) error {
	component, path, ok := parseDiscoveryTopic(prefix, message.Topic)
	if !ok {
		return nil
	}
	s.m.Lock()
	defer s.m.Unlock()
	s.version++
	if component == deviceTopic {
		return tooLarge(s.handleDevice(message, path))
	}
	key := entityKey{component, path}
	if len(message.Payload) == 0 {
		s.remove(key, message.Topic)
		return nil
	}
	expanded, err := ExpandDiscoveryConfig(message.Payload)
	switch {
	case errors.Is(err, ErrDiscoveryMigration):
		s.release(message.Topic)
	case err == nil:
		s.announce(key, message.Topic, expanded)
	}
	return tooLarge(err)
}

// tooLarge keeps the errors worth reporting.
func tooLarge(err error) error {
	if errors.Is(err, ErrDiscoveryTooLarge) {
		return err
	}
	return nil
}

func (s *discoveryStore) handleDevice(message Message, path string) error {
	if len(message.Payload) == 0 {
		for key := range s.claims {
			s.remove(key, message.Topic)
		}
		return nil
	}
	components, err := ExpandDeviceDiscovery(message.Payload)
	if errors.Is(err, ErrDiscoveryMigration) {
		s.release(message.Topic)
		return nil
	}
	if err != nil {
		return err
	}
	// The discovery id of a component is "<object_id> [<node_id> ]<id>".
	parent := path
	if node, object, ok := strings.Cut(path, "/"); ok {
		parent = object + "/" + node
	}
	for _, component := range components {
		key := entityKey{component.Platform, parent + "/" + component.ID}
		if component.Config == nil {
			s.remove(key, message.Topic)
			continue
		}
		s.announce(key, message.Topic, component.Config)
	}
	return nil
}

func (s *discoveryStore) announce(key entityKey, topic string, payload []byte) {
	var config entity.Config
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&config); err != nil {
		return
	}
	if s.claims == nil {
		s.claims = map[entityKey]*claim{}
	}
	c := s.claims[key]
	if c == nil {
		c = &claim{owner: topic, configs: map[string]entity.Config{}}
		s.claims[key] = c
	}
	c.configs[topic] = config
}

// remove withdraws what topic announced about an entity. Removing by the owner
// removes the entity: what other topics announced meanwhile was refused.
func (s *discoveryStore) remove(key entityKey, topic string) {
	c := s.claims[key]
	if c == nil {
		return
	}
	if c.owner == topic {
		delete(s.claims, key)
		return
	}
	delete(c.configs, topic)
}

// release handles a migration request: the topic gives up its entities, and
// each passes to a topic waiting to announce it.
func (s *discoveryStore) release(topic string) {
	for key, c := range s.claims {
		delete(c.configs, topic)
		if c.owner != topic {
			continue
		}
		if len(c.configs) == 0 {
			delete(s.claims, key)
			continue
		}
		c.owner = slices.Min(slices.Collect(maps.Keys(c.configs)))
	}
}

func (c *claim) config() entity.Config { return c.configs[c.owner] }

// ids returns the paths of a component's discovered entities in stable order.
func (s *discoveryStore) ids(component string) []string {
	s.m.Lock()
	defer s.m.Unlock()
	return s.sortedPaths(component)
}

func (s *discoveryStore) sortedPaths(component string) []string {
	paths := []string{}
	for key := range s.claims {
		if key.component == component {
			paths = append(paths, key.path)
		}
	}
	slices.Sort(paths)
	return paths
}

// lookup resolves a component's config by path, falling back to unique_id.
func (s *discoveryStore) lookup(component, id string) entity.Config {
	s.m.Lock()
	defer s.m.Unlock()
	if c := s.claims[entityKey{component, id}]; c != nil {
		return c.config()
	}
	for _, path := range s.sortedPaths(component) {
		config := s.claims[entityKey{component, path}].config()
		if unique, ok := config.String("unique_id"); ok && unique == id {
			return config
		}
	}
	return nil
}

// parseDiscoveryTopic splits a discovery config topic,
// {prefix}/{component}/[{node_id}/]{object_id}/config, into the component and
// the path.
func parseDiscoveryTopic(prefix, topic string) (component, path string, ok bool) {
	rest, ok := strings.CutPrefix(topic, prefix+"/")
	if !ok {
		return "", "", false
	}
	rest, ok = strings.CutSuffix(rest, "/config")
	if !ok {
		return "", "", false
	}
	segments := strings.Split(rest, "/")
	if len(segments) < 2 || len(segments) > 3 {
		return "", "", false
	}
	for _, segment := range segments {
		if !discoveryID.MatchString(segment) {
			return "", "", false
		}
	}
	return segments[0], strings.Join(segments[1:], "/"), true
}
