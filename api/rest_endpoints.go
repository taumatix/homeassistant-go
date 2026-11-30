package api

import "context"

// The REST endpoints that take at most a path parameter. Those with query
// parameters, request bodies or binary answers are in rest.go and
// rest_stream.go. coverage_test.go lists which method covers which endpoint.

// GetAPIStatus calls GET /api/.
func (c *Client) GetAPIStatus(ctx context.Context) (*APIStatus, error) {
	return getJSON[*APIStatus](ctx, c, "/api/")
}

// GetConfig calls GET /api/config.
func (c *Client) GetConfig(ctx context.Context) (*Config, error) {
	return getJSON[*Config](ctx, c, "/api/config")
}

// GetCoreState calls GET /api/core/state.
func (c *Client) GetCoreState(ctx context.Context) (*CoreState, error) {
	return getJSON[*CoreState](ctx, c, "/api/core/state")
}

// GetComponents calls GET /api/components.
func (c *Client) GetComponents(ctx context.Context) ([]string, error) {
	return getJSON[[]string](ctx, c, "/api/components")
}

// GetEvents calls GET /api/events.
func (c *Client) GetEvents(ctx context.Context) ([]Event, error) {
	return getJSON[[]Event](ctx, c, "/api/events")
}

// GetServices calls GET /api/services.
func (c *Client) GetServices(ctx context.Context) ([]Service, error) {
	return getJSON[[]Service](ctx, c, "/api/services")
}

// GetStates calls GET /api/states.
func (c *Client) GetStates(ctx context.Context) ([]StateEntry, error) {
	return getJSON[[]StateEntry](ctx, c, "/api/states")
}

// GetState calls GET /api/states/<entity_id>.
func (c *Client) GetState(ctx context.Context, entityID string) (*StateEntry, error) {
	return getJSON[*StateEntry](ctx, c, "/api/states/"+entityID)
}

// DeleteState calls DELETE /api/states/<entity_id>.
func (c *Client) DeleteState(ctx context.Context, entityID string) error {
	return deleteResource(ctx, c, "/api/states/"+entityID)
}

// GetCalendars calls GET /api/calendars.
func (c *Client) GetCalendars(ctx context.Context) ([]Calendar, error) {
	return getJSON[[]Calendar](ctx, c, "/api/calendars")
}

// GetErrorLog calls GET /api/error_log, which answers in plain text.
func (c *Client) GetErrorLog(ctx context.Context) (string, error) {
	return getText(ctx, c, "/api/error_log")
}
