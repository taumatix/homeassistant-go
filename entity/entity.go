// Package entity is the transport-neutral runtime behind the domain packages
// (domains/light, domains/climate, ...).
//
// A domain package declares what its entities are: a Description saying how
// their state is read over MQTT, and one Command per method. A Transport
// carries those declarations to Home Assistant; api.Client (HTTP) and
// mqtt.Client (MQTT) are the two this module ships.
//
// To fake Home Assistant in a unit test, implement Transport and Link, or test
// at the wire with the api/apitest and mqtt/mqtttest packages. Transport and
// Link do not gain methods within a major version.
package entity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	ha "github.com/taumatix/homeassistant-go"
)

// Transport reaches the entities of Home Assistant.
type Transport interface {
	// Entity returns the link to one entity. It does no I/O and never fails:
	// an unknown id is reported by the link's methods.
	Entity(domain *Description, id string) Link
	// EntityIDs lists the ids of the domain's entities this transport can see.
	EntityIDs(ctx context.Context, domain *Description) ([]string, error)
}

// Link is one entity as seen through a Transport.
type Link interface {
	// ID identifies the entity in the transport's own terms.
	ID() string
	// Snapshot returns the current state.
	Snapshot(ctx context.Context) (*Snapshot, error)
	// Watch calls fn on every state change until the returned function is
	// called. old is nil for an entity not seen before, new is nil when the
	// entity is removed.
	Watch(ctx context.Context, fn func(old, new *Snapshot)) (ha.Unsubscribe, error)
	// Execute carries out one command.
	Execute(ctx context.Context, command Command) error
}

// DeliveryReporter is an optional interface of a Link, for a state change which
// cannot be delivered and so has no caller to return an error to.
type DeliveryReporter interface {
	ReportDeliveryError(err error)
}

// Snapshot is an entity state before typing. Attributes are keyed by Home
// Assistant's wire names.
type Snapshot struct {
	EntityID   string
	State      string
	Attributes map[string]any
}

// State is the typed snapshot of an entity whose attributes are A.
type State[A any] struct {
	EntityID string
	// State is the raw entity state; "unavailable" and "unknown" are always possible.
	State      string
	Attributes A
}

// Decode types a snapshot. A nil snapshot decodes to a nil state.
func Decode[A any](snapshot *Snapshot) (*State[A], error) {
	if snapshot == nil {
		return nil, nil
	}
	state := &State[A]{EntityID: snapshot.EntityID, State: snapshot.State}
	encoded, err := json.Marshal(snapshot.Attributes)
	if err != nil {
		return nil, fmt.Errorf("%s: encoding attributes: %w", snapshot.EntityID, err)
	}
	if err := json.Unmarshal(encoded, &state.Attributes); err != nil {
		return nil, fmt.Errorf("%s: decoding attributes: %w", snapshot.EntityID, err)
	}
	return state, nil
}

// Handle is the part of a domain's Entity type that is the same for every
// domain. Domain packages embed it and add their commands.
type Handle[A any] struct {
	link Link
}

// NewHandle returns the handle of one entity.
func NewHandle[A any](transport Transport, domain *Description, id string) Handle[A] {
	return Handle[A]{link: transport.Entity(domain, id)}
}

// List returns one T per entity of the domain, built by wrap.
func List[T any](ctx context.Context, transport Transport, domain *Description, wrap func(id string) T) ([]T, error) {
	ids, err := transport.EntityIDs(ctx, domain)
	if err != nil {
		return nil, err
	}
	entities := make([]T, 0, len(ids))
	for _, id := range ids {
		entities = append(entities, wrap(id))
	}
	return entities, nil
}

// ID identifies the entity: a "light.kitchen" entity id over HTTP, the
// discovery object path over MQTT.
func (h Handle[A]) ID() string { return h.link.ID() }

// State returns the current state of the entity.
func (h Handle[A]) State(ctx context.Context) (*State[A], error) {
	snapshot, err := h.link.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return Decode[A](snapshot)
}

// Subscribe invokes callback on every state change. old is nil for an entity
// not seen before, new is nil when the entity is removed. A change whose
// attributes do not decode is not delivered: a Link which is a
// DeliveryReporter is told why, as this module's transports are.
func (h Handle[A]) Subscribe(ctx context.Context, callback func(old, new *State[A])) (ha.Unsubscribe, error) {
	if callback == nil {
		return nil, fmt.Errorf("callback must not be nil")
	}
	return h.link.Watch(ctx, func(oldSnapshot, newSnapshot *Snapshot) {
		oldState, oldErr := Decode[A](oldSnapshot)
		newState, newErr := Decode[A](newSnapshot)
		if err := errors.Join(oldErr, newErr); err != nil {
			if reporter, ok := h.link.(DeliveryReporter); ok {
				reporter.ReportDeliveryError(fmt.Errorf("state change not delivered: %w", err))
			}
			return
		}
		callback(oldState, newState)
	})
}

// Execute carries out a command. The domain packages' methods are built on it;
// call it directly for a service or topic they do not cover.
func (h Handle[A]) Execute(ctx context.Context, command Command) error {
	return h.link.Execute(ctx, command)
}
