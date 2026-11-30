package apitest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/api/apitest"
)

// TestClientRoundTrip drives a real api.Client against the fake: scripted answer
// in, recorded request out, and the auth and not-found behaviour Home Assistant has.
func TestClientRoundTrip(t *testing.T) {
	ctx := context.Background()
	server := apitest.New(t)
	server.HandleJSON(t, "GET", "/api/states", []map[string]any{{"entity_id": "light.kitchen", "state": "on"}})

	states, err := server.Client().GetStates(ctx)
	require.NoError(t, err)
	require.Len(t, states, 1)
	assert.Equal(t, "light.kitchen", states[0].EntityID)
	assert.Equal(t, []apitest.Request{{Method: "GET", Path: "/api/states"}}, server.Requests())

	server.Handle("GET", "/api/config", 500, "boom")
	_, err = server.Client().GetConfig(ctx)
	var statusErr *api.StatusError
	require.ErrorAs(t, err, &statusErr)
	assert.Equal(t, 500, statusErr.Code)

	_, err = api.NewClient(api.WithBaseURL(server.URL), api.WithAuthToken("wrong")).GetStates(ctx)
	require.ErrorAs(t, err, &statusErr)
	assert.Equal(t, 401, statusErr.Code)
}
