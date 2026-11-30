package api

import (
	"context"
	"fmt"
	"maps"
	"strings"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/entity"
)

// Client is the HTTP entity.Transport: entities are those Home Assistant knows
// about, commands are service calls and watching rides the WebSocket API.
var _ entity.Transport = (*Client)(nil)

// Entity returns the link to an entity. The "<domain>." prefix of id may be
// omitted.
func (c *Client) Entity(domain *entity.Description, id string) entity.Link {
	if !strings.HasPrefix(id, domain.Domain+".") {
		id = domain.Domain + "." + id
	}
	return &httpLink{c: c, domain: domain.Domain, entityID: id}
}

// EntityIDs lists the entity ids of the domain Home Assistant currently has.
func (c *Client) EntityIDs(ctx context.Context, domain *entity.Description) ([]string, error) {
	states, err := c.GetStates(ctx)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, state := range states {
		if strings.HasPrefix(state.EntityID, domain.Domain+".") {
			ids = append(ids, state.EntityID)
		}
	}
	return ids, nil
}

type httpLink struct {
	c        *Client
	domain   string
	entityID string
}

func (l *httpLink) ID() string { return l.entityID }

func (l *httpLink) Snapshot(ctx context.Context) (*entity.Snapshot, error) {
	state, err := l.c.GetState(ctx, l.entityID)
	if err != nil {
		return nil, err
	}
	return snapshotOf(state), nil
}

func (l *httpLink) Execute(ctx context.Context, command entity.Command) error {
	if command.Service == "" {
		return fmt.Errorf("%s %q: %s has no Home Assistant service; use the MQTT client", l.domain, l.entityID, command.Name)
	}
	data := map[string]any{"entity_id": l.entityID}
	maps.Copy(data, command.Data)
	_, err := l.c.CallService(ctx, l.domain, command.Service, data)
	return err
}

// Watch follows the entity's state_changed events on the client's shared
// WebSocket connection.
func (l *httpLink) Watch(ctx context.Context, fn func(old, new *entity.Snapshot)) (ha.Unsubscribe, error) {
	ws, err := l.c.sharedWS(ctx)
	if err != nil {
		return nil, err
	}
	subscription, err := ws.SubscribeEvents(ctx, "state_changed", func(event WSEvent) {
		changed, err := event.StateChanged()
		if err != nil {
			l.ReportDeliveryError(fmt.Errorf("unreadable state_changed event: %w", err))
			return
		}
		if changed.EntityID != l.entityID {
			return
		}
		fn(snapshotOf(changed.OldState), snapshotOf(changed.NewState))
	})
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		return ws.UnsubscribeEvents(ctx, subscription)
	}, nil
}

// ReportDeliveryError makes the link an entity.DeliveryReporter: the error goes
// to WithOnError.
func (l *httpLink) ReportDeliveryError(err error) {
	if l.c.onError != nil {
		go l.c.onError(fmt.Errorf("%s: %w", l.entityID, err))
	}
}

// snapshotOf converts a state entry; nil (entity created or removed) stays nil.
func snapshotOf(state *StateEntry) *entity.Snapshot {
	if state == nil {
		return nil
	}
	return &entity.Snapshot{EntityID: state.EntityID, State: state.State, Attributes: state.Attributes}
}
