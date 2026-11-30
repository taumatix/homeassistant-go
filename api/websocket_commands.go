package api

import (
	"context"
	"encoding/json"
)

// The WebSocket commands that send parameters and decode a result. The
// connection, subscriptions and service calls are in websocket.go.
// coverage_test.go lists which method covers which message type.

// command issues a command and decodes its result into T.
func command[T any](ctx context.Context, c *WSConn, messageType string, payload map[string]any) (T, error) {
	var result T
	raw, err := c.Call(ctx, messageType, payload)
	if err != nil {
		return result, err
	}
	err = json.Unmarshal(raw, &result)
	return result, err
}

// FireEvent issues the "fire_event" command; eventData may be nil.
func (c *WSConn) FireEvent(ctx context.Context, eventType string, eventData any) (map[string]any, error) {
	payload := map[string]any{"event_type": eventType}
	if eventData != nil {
		payload["event_data"] = eventData
	}
	return command[map[string]any](ctx, c, "fire_event", payload)
}

// GetConfig issues the "get_config" command.
func (c *WSConn) GetConfig(ctx context.Context) (*Config, error) {
	return command[*Config](ctx, c, "get_config", nil)
}

// GetPanels issues the "get_panels" command.
func (c *WSConn) GetPanels(ctx context.Context) (map[string]any, error) {
	return command[map[string]any](ctx, c, "get_panels", nil)
}

// GetServices issues the "get_services" command.
func (c *WSConn) GetServices(ctx context.Context) (map[string]map[string]ServiceDescription, error) {
	return command[map[string]map[string]ServiceDescription](ctx, c, "get_services", nil)
}
