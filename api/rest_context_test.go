package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRESTMethodsReturnStatusError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "entity not found", http.StatusNotFound)
	}))
	defer server.Close()
	c := NewClient(WithBaseURL(server.URL))

	_, err := c.GetState(context.Background(), "light.missing")

	var status *StatusError
	require.True(t, errors.As(err, &status), "got %v", err)
	assert.Equal(t, http.StatusNotFound, status.Code)
	assert.Equal(t, "entity not found", status.Body)
}

func TestRESTMethodsHonourContextCancellation(t *testing.T) {
	released := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-released
	}))
	defer server.Close()
	defer close(released)
	c := NewClient(WithBaseURL(server.URL))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.CallService(ctx, "light", "turn_on", nil)

	assert.ErrorIs(t, err, context.Canceled)
}
