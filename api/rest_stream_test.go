package api_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/api/apitest"
)

func TestGetCoreState(t *testing.T) {
	fake := apitest.New(t)
	fake.Handle(http.MethodGet, "/api/core/state", http.StatusOK,
		`{"state":"STARTING","recorder_state":{"migration_in_progress":false,"migration_is_live":true}}`)

	got, err := fake.Client().GetCoreState(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "STARTING", got.State)
	assert.False(t, got.RecorderState.MigrationInProgress)
	assert.True(t, got.RecorderState.MigrationIsLive)
}

func streamServer(t *testing.T, handler http.HandlerFunc) *api.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return api.NewClient(api.WithBaseURL(server.URL), api.WithAuthToken(apitest.Token))
}

func TestStreamEventsReadsEventsAndSkipsPings(t *testing.T) {
	var query, auth string
	c := streamServer(t, func(w http.ResponseWriter, r *http.Request) {
		query, auth = r.URL.RawQuery, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: ping\n\n")
		_, _ = io.WriteString(w, `data: {"event_type":"state_changed","data":{"entity_id":"light.hall"},"origin":"REMOTE"}`+"\n\n")
		_, _ = io.WriteString(w, `data: {"event_type":"call_service","data":{}}`+"\n\n")
	})

	stream, err := c.StreamEvents(context.Background(), "state_changed", "call_service")
	require.NoError(t, err)
	defer func() { _ = stream.Close() }()

	first, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, "state_changed", first.EventType)
	assert.Equal(t, "REMOTE", first.Origin)
	second, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, "call_service", second.EventType)
	_, err = stream.Next()
	assert.ErrorIs(t, err, io.EOF)
	assert.Equal(t, "restrict=state_changed%2Ccall_service", query)
	assert.Equal(t, "Bearer "+apitest.Token, auth)
}

func TestStreamEventsStatusError(t *testing.T) {
	c := streamServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "403: Forbidden", http.StatusForbidden)
	})

	_, err := c.StreamEvents(context.Background())

	var status *api.StatusError
	require.True(t, errors.As(err, &status), "got %v", err)
	assert.Equal(t, http.StatusForbidden, status.Code)
}

func TestStreamEventsEndsWithContext(t *testing.T) {
	c := streamServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := c.StreamEvents(ctx)
	require.NoError(t, err)
	defer func() { _ = stream.Close() }()

	time.AfterFunc(50*time.Millisecond, cancel)
	_, err = stream.Next()

	assert.ErrorIs(t, err, context.Canceled)
}
