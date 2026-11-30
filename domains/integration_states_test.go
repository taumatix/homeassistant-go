//go:build integration

package domains_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/domains/aitask"
	"github.com/taumatix/homeassistant-go/domains/assistsatellite"
	"github.com/taumatix/homeassistant-go/domains/remote"
	"github.com/taumatix/homeassistant-go/domains/todo"
	"github.com/taumatix/homeassistant-go/domains/tts"
	"github.com/taumatix/homeassistant-go/entity"
	hatest "github.com/taumatix/homeassistant-go/internal/test"
)

func TestMain(m *testing.M) {
	code := m.Run()
	hatest.Stop()
	os.Exit(code)
}

// Every state the real Home Assistant publishes for a covered domain must
// decode into that domain's attributes. The test configuration creates no
// ai_task, assist_satellite, remote, todo or tts entity today, so those are only
// checked once it does.
func TestEveryLiveStateDecodes(t *testing.T) {
	h := hatest.Start(t)
	client := api.NewClient(api.WithAuthToken(h.Token), api.WithBaseURL(h.BaseURL))
	all := map[string]func(*entity.Snapshot) (any, error){
		aitask.Domain:          decodeAs[aitask.Attributes],
		assistsatellite.Domain: decodeAs[assistsatellite.Attributes],
		remote.Domain:          decodeAs[remote.Attributes],
		todo.Domain:            decodeAs[todo.Attributes],
		tts.Domain:             decodeAs[tts.Attributes],
	}
	for domain, decode := range decoders {
		all[domain] = decode
	}

	states, err := client.GetStates(context.Background())
	require.NoError(t, err)

	seen := map[string]bool{}
	for _, state := range states {
		domain, _, _ := strings.Cut(state.EntityID, ".")
		decode, ok := all[domain]
		if !ok {
			continue
		}
		seen[domain] = true
		_, err := decode(&entity.Snapshot{EntityID: state.EntityID, State: state.State, Attributes: state.Attributes})
		assert.NoError(t, err, state.EntityID)
	}
	names := []string{}
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	t.Logf("decoded live states of: %s", strings.Join(names, ", "))
	assert.Greater(t, len(names), 25)
}
