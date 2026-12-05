package examples_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/api/apitest"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/internal/docsite/examples"
	"github.com/taumatix/homeassistant-go/internal/testpki"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

const thermostatState = `{"entity_id":"climate.living_room","state":"heat","attributes":{"current_temperature":20.5}}`

func context10s(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func connected(t *testing.T, ctx context.Context, broker *mqtttest.Broker) *mqtt.Client {
	t.Helper()
	client, err := examples.OverMQTT(ctx, broker.URL())
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close(context.Background()) })
	return client
}

func TestFirstCommandCallsTheService(t *testing.T) {
	server := apitest.New(t)
	server.Handle("POST", "/api/services/light/turn_on", http.StatusOK, `[]`)

	require.NoError(t, examples.FirstCommand(context10s(t), server.URL, apitest.Token))

	requests := server.Requests()
	require.Len(t, requests, 1)
	assert.JSONEq(t, `{"entity_id":"light.kitchen","brightness_pct":80,"transition":2}`, string(requests[0].Body))
}

func TestReadStateAndCommandOverHTTP(t *testing.T) {
	server := apitest.New(t)
	server.Handle("GET", "/api/states/climate.living_room", http.StatusOK, thermostatState)
	server.Handle("POST", "/api/services/climate/set_hvac_mode", http.StatusOK, `[]`)
	server.Handle("POST", "/api/services/climate/set_temperature", http.StatusOK, `[]`)
	server.Handle("GET", "/api/states", http.StatusOK, "["+thermostatState+"]")
	ctx := context10s(t)

	summary, err := examples.ReadState(ctx, server.Client())
	require.NoError(t, err)
	assert.Equal(t, "heat at 20.5", summary)

	require.NoError(t, examples.Command(ctx, server.Client()))

	ids, err := examples.List(ctx, server.Client())
	require.NoError(t, err)
	assert.Equal(t, []string{"climate.living_room"}, ids)
}

// A second client discovers the served thermostat and drives it, so both sides
// of the guide meet on a real broker.
func TestAServedThermostatIsControlledOverARealBroker(t *testing.T) {
	broker := mqtttest.New(t)
	ctx := context10s(t)
	device, err := examples.Thermostat(ctx, connected(t, ctx, broker))
	require.NoError(t, err)
	controller := connected(t, ctx, broker)
	id := device.ObjectRef().ObjectID

	changes := make(chan string, 16)
	thermostat := climate.Get(controller, id)
	unsubscribe, err := thermostat.Subscribe(ctx, func(_, new *climate.State) {
		if new != nil {
			changes <- new.State
		}
	})
	require.NoError(t, err)
	defer func() { _ = unsubscribe(ctx) }()

	require.NoError(t, thermostat.SetHVACMode(ctx, climate.HVACModeHeat))

	require.Eventually(t, func() bool {
		for {
			select {
			case state := <-changes:
				if state == "heat" {
					return true
				}
			default:
				return false
			}
		}
	}, 5*time.Second, 10*time.Millisecond, "the device never reported heat")
}

func TestWatchListAndTheHTTPOnlyCommandOverMQTT(t *testing.T) {
	broker := mqtttest.New(t)
	ctx := context10s(t)
	_, err := examples.Thermostat(ctx, connected(t, ctx, broker))
	require.NoError(t, err)
	controller := connected(t, ctx, broker)

	ids, err := examples.List(ctx, controller)
	require.NoError(t, err)
	assert.Equal(t, []string{"living-room-hvac"}, ids)

	sent, err := examples.Toggle(ctx, controller)
	require.NoError(t, err)
	assert.False(t, sent, "toggle has no MQTT topic")
}

func TestWatchReturnsAWorkingUnsubscribe(t *testing.T) {
	broker := mqtttest.New(t)
	ctx := context10s(t)
	serving := connected(t, ctx, broker)
	device, err := climate.NewDevice(ctx, serving, "living_room")
	require.NoError(t, err)
	var seen atomic.Value

	unsubscribe, err := examples.Watch(ctx, connected(t, ctx, broker), func(state string) { seen.Store(state) })
	require.NoError(t, err)
	require.NoError(t, device.ReportHVACMode(ctx, climate.HVACModeCool))

	require.Eventually(t, func() bool { return seen.Load() == "cool" }, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, unsubscribe(ctx))
}

func TestGroupedSensorsAnnounceOneDevice(t *testing.T) {
	broker := mqtttest.New(t)
	ctx := context10s(t)

	devices, err := examples.Grouped(ctx, connected(t, ctx, broker))
	require.NoError(t, err)

	require.Len(t, devices, 2)
	broker.AwaitPayload(t, devices[0].Config().StateTopic, "21.5")
	_, retained := broker.Retained(devices[0].Config().StateTopic)
	assert.False(t, retained)
	for _, device := range devices {
		assert.Equal(t, []string{"weather-station-1"}, device.Config().Device.Identifiers)
	}
}

func TestResilientClientRepublishesOnConnection(t *testing.T) {
	broker := mqtttest.New(t)
	ctx := context10s(t)
	var republished atomic.Bool

	client, err := examples.Resilient(ctx, broker.URL(), slog.New(slog.NewTextHandler(io.Discard, nil)),
		func() { republished.Store(true) })
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close(context.Background()) })

	require.Eventually(t, republished.Load, 5*time.Second, 10*time.Millisecond)
}

func TestSecuredClientUsesCertificateAndPassword(t *testing.T) {
	p, err := testpki.Generate(time.Hour)
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, p.WriteFiles(dir))
	broker := mqtttest.NewTLS(t, p.ServerTLS(true))
	broker.RequireCredentials("ha", "s3cret")

	client, err := examples.Secured(context10s(t), broker.URL(),
		filepath.Join(dir, "ca.crt"), filepath.Join(dir, "client.crt"), filepath.Join(dir, "client.key"), "ha", "s3cret")
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close(context.Background()) })

	cert := broker.PeerCertificate(t, "my-device")
	require.NotNil(t, cert)
	assert.Equal(t, testpki.ClientCommonName, cert.Subject.CommonName)
	assert.Equal(t, "ha", broker.Username(t, "my-device"))
}

func TestExpandReadsAnAbbreviatedPayload(t *testing.T) {
	config, err := examples.Expand([]byte(`{"~":"home/lamp","cmd_t":"~/set","stat_t":"~/state","uniq_id":"lamp"}`))
	require.NoError(t, err)

	assert.Equal(t, "home/lamp/set", config.CommandTopic)
}

func TestRESTReadsAndReportsARefusal(t *testing.T) {
	server := apitest.New(t)
	server.Handle("GET", "/api/states", http.StatusOK, "["+thermostatState+"]")
	server.Handle("POST", "/api/services/light/turn_on", http.StatusBadRequest, "no such entity")

	_, err := examples.REST(context10s(t), server.Client())

	assert.ErrorContains(t, err, "the call was refused: no such entity")
}

// webSocketHomeAssistant speaks the handshake and sends one state_changed event.
func webSocketHomeAssistant(t *testing.T) *httptest.Server {
	t.Helper()
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.WriteJSON(map[string]any{"type": "auth_required"})
		message := map[string]any{}
		_ = conn.ReadJSON(&message)
		_ = conn.WriteJSON(map[string]any{"type": "auth_ok"})
		for conn.ReadJSON(&message) == nil {
			_ = conn.WriteJSON(map[string]any{"id": message["id"], "type": "result", "success": true})
			if message["type"] == "subscribe_events" {
				_ = conn.WriteJSON(map[string]any{"id": message["id"], "type": "event", "event": map[string]any{
					"event_type": "state_changed", "data": map[string]any{"entity_id": "switch.lamp"},
				}})
			}
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestEventsDeliversStateChanges(t *testing.T) {
	fake := webSocketHomeAssistant(t)
	client := api.NewClient(api.WithBaseURL(fake.URL), api.WithAuthToken("token"))
	changed := make(chan string, 1)

	stop, err := examples.Events(context10s(t), client, func(id string) { changed <- id })
	require.NoError(t, err)

	select {
	case id := <-changed:
		assert.Equal(t, "switch.lamp", id)
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	require.NoError(t, stop())
}
