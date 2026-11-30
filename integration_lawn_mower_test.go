//go:build integration

package ha_test

import (
	"context"
	"github.com/taumatix/homeassistant-go/domains/lawnmower"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/api"
)

// TestMQTTLawnMowerCommands serves a lawn mower with the library and drives it from a real Home
// Assistant: each service call must reach exactly its own callback, and the reported activity
// must show up as the entity state.
func TestMQTTLawnMowerCommands(t *testing.T) {
	e := newMQTTTestEnv(t)

	calls := make(chan string, 8)
	device, err := lawnmower.NewDevice(e.ctx, e.mqtt, e.prefix+"/mower",
		lawnmower.WithName(e.prefix+" mower"),
		lawnmower.WithDeviceDetails(*e.device()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = device.Delete(context.Background()) })
	device.OnStartMowingCommand(func(context.Context) error { calls <- "start_mowing"; return nil })
	device.OnPauseCommand(func(context.Context) error { calls <- "pause"; return nil })
	device.OnDockCommand(func(context.Context) error { calls <- "dock"; return nil })

	entityID := e.findEntity(t, "lawn_mower")

	require.NoError(t, device.ReportState(e.ctx, "docked"))
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "docked" }, "reported activity should be the entity state")

	for _, service := range []string{"start_mowing", "pause", "dock"} {
		_, err := e.rest.CallService(context.Background(), "lawn_mower", service, map[string]any{"entity_id": entityID})
		require.NoError(t, err, service)
		require.Equal(t, service, waitCommand(t, calls))
	}
	require.Empty(t, calls, "no service call may reach another callback")
}
