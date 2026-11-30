package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/entity"
)

func TestAStateChangeWhichDoesNotDecodeReachesOnError(t *testing.T) {
	server := fakeHAWebSocketWith(t, "secret", map[string]any{"count": "many"})
	defer server.Close()
	reported := make(chan error, 1)
	client := NewClient(WithBaseURL(server.URL), WithAuthToken("secret"),
		WithOnError(func(err error) { reported <- err }))
	defer func() { assert.NoError(t, client.Close()) }()
	handle := entity.NewHandle[struct {
		Count int `json:"count"`
	}](client, &entity.Description{Domain: "switch"}, "fake")

	_, err := handle.Subscribe(t.Context(), func(_, _ *entity.State[struct {
		Count int `json:"count"`
	}]) {
		t.Error("an undecodable change was delivered")
	})
	require.NoError(t, err)

	select {
	case err := <-reported:
		assert.ErrorContains(t, err, "switch.fake: state change not delivered")
	case <-time.After(10 * time.Second):
		t.Fatal("nothing reported")
	}
}
