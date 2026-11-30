//go:build integration

package ha_test

// Home Assistant and this library read the same short discovery forms: each
// test announces a payload as text, then checks what Home Assistant made of it
// against what the library's controller makes of it.

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
)

func stateIs(want string) func(*api.StateEntry) bool {
	return func(s *api.StateEntry) bool { return s.State == want }
}

// fill puts the run prefix wherever the text says PREFIX.
func (e *mqttTestEnv) fill(text string) string {
	return strings.ReplaceAll(text, "PREFIX", e.prefix)
}

// toggle asks Home Assistant to turn a switch on and expects the command on
// the given topic's channel.
func (e *mqttTestEnv) toggle(t *testing.T, entityID string, commands <-chan string) {
	t.Helper()
	_, err := e.rest.CallService(context.Background(), "switch", "turn_on", map[string]any{"entity_id": entityID})
	require.NoError(t, err)
	require.Equal(t, "ON", waitCommand(t, commands))
}

// controls checks that the library's controller commands the switch on the
// same topic Home Assistant does.
func (e *mqttTestEnv) controls(t *testing.T, id string, commands <-chan string) {
	t.Helper()
	require.NoError(t, switches.Get(e.mqtt, id).TurnOff(e.ctx))
	require.Equal(t, "OFF", waitCommand(t, commands))
}

// reads checks that Home Assistant and the controller both see the switch
// follow what is published on its state topic.
func (e *mqttTestEnv) reads(t *testing.T, entityID, id, stateTopic string) {
	t.Helper()
	e.retain(t, stateTopic, "ON")
	e.waitState(t, entityID, stateIs("on"), "Home Assistant should follow "+stateTopic)
	require.Eventually(t, func() bool {
		state, err := switches.Get(e.mqtt, id).State(e.ctx)
		return err == nil && state.State == "on"
	}, 10*time.Second, 100*time.Millisecond, "the controller should follow %s", stateTopic)
}

func TestMQTTAbbreviatedDiscovery(t *testing.T) {
	e := newMQTTTestEnv(t)
	commands := e.commands(t, e.fill("PREFIX/relay/set"))
	e.retain(t, e.fill("homeassistant/switch/PREFIX/relay/config"), e.fill(`{
	  "~": "PREFIX/relay", "name": "PREFIX relay", "uniq_id": "PREFIX_relay",
	  "cmd_t": "~/set", "stat_t": "~/state",
	  "avty": {"t": "~/available"},
	  "dev": {"ids": "PREFIX_device", "name": "PREFIX device", "mf": "homeassistant-go"},
	  "o": {"name": "homeassistant-go", "sw": "1"}
	}`))
	entityID := e.findEntity(t, "switch")
	e.waitState(t, entityID, stateIs("unavailable"), "Home Assistant should watch the availability topic")
	e.retain(t, e.fill("PREFIX/relay/available"), "online")
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State != "unavailable" }, "and follow it")

	e.toggle(t, entityID, commands)
	e.controls(t, e.fill("PREFIX_relay"), commands)
	e.reads(t, entityID, e.fill("PREFIX_relay"), e.fill("PREFIX/relay/state"))
}

const deviceAnnouncement = `{
  "dev": {"ids": "PREFIX_hub", "name": "PREFIX hub"},
  "o": {"name": "homeassistant-go"},
  "stat_t": "PREFIX/shared/state",
  "cmps": {
    "relay": {"p": "switch", "name": "PREFIX relay", "uniq_id": "PREFIX_hub_relay", "~": "PREFIX/hub", "cmd_t": "~/set"},
    "meter": {"p": "sensor", "name": "PREFIX meter", "uniq_id": "PREFIX_hub_meter", "stat_t": "PREFIX/meter/state", "unit_of_meas": "W"}
  }
}`

func TestMQTTDeviceDiscovery(t *testing.T) {
	e := newMQTTTestEnv(t)
	commands := e.commands(t, e.fill("PREFIX/hub/set"))
	topic := e.fill("homeassistant/device/PREFIX/config")
	e.retain(t, topic, e.fill(deviceAnnouncement))
	relay := e.findEntity(t, "switch")
	meter := e.findEntity(t, "sensor")

	e.toggle(t, relay, commands)
	e.controls(t, e.fill("PREFIX_hub_relay"), commands)
	e.reads(t, relay, e.fill("PREFIX_hub_relay"), e.fill("PREFIX/shared/state"))

	e.retain(t, e.fill("PREFIX/meter/state"), "12.5")
	e.waitState(t, meter, stateIs("12.5"), "the component's own state topic should win over the shared one")
	meterID := e.fill("PREFIX_hub_meter")
	require.Eventually(t, func() bool {
		state, err := sensor.Get(e.mqtt, meterID).State(e.ctx)
		return err == nil && state.State == "12.5"
	}, 10*time.Second, 100*time.Millisecond)

	// Naming only the platform removes a component, here and there.
	require.NoError(t, e.mqtt.Publish(e.ctx, topic, []byte(e.fill(
		`{"dev":{"ids":"PREFIX_hub","name":"PREFIX hub"},"o":{"name":"homeassistant-go"},"cmps":{"meter":{"p":"sensor"}}}`)), 1, true))
	require.Eventually(t, func() bool {
		_, err := e.rest.GetState(context.Background(), meter)
		return err != nil
	}, 20*time.Second, 250*time.Millisecond, "Home Assistant should drop the meter")
	require.Eventually(t, func() bool { return !e.lists(t, sensorIDs, "PREFIX/meter") }, 10*time.Second, 100*time.Millisecond)
	assert.True(t, e.lists(t, switchIDs, "PREFIX/relay"), "an omitted component stays")
	e.toggle(t, relay, commands)
}

func switchIDs(e *mqttTestEnv) ([]string, error) {
	list, err := switches.List(e.ctx, e.mqtt)
	ids := make([]string, 0, len(list))
	for _, entity := range list {
		ids = append(ids, entity.ID())
	}
	return ids, err
}

func sensorIDs(e *mqttTestEnv) ([]string, error) {
	list, err := sensor.List(e.ctx, e.mqtt)
	ids := make([]string, 0, len(list))
	for _, entity := range list {
		ids = append(ids, entity.ID())
	}
	return ids, err
}

// lists says whether the controller lists the object path.
func (e *mqttTestEnv) lists(t *testing.T, ids func(*mqttTestEnv) ([]string, error), path string) bool {
	t.Helper()
	list, err := ids(e)
	require.NoError(t, err)
	return slices.Contains(list, e.fill(path))
}

// The documented move from a single component topic to device discovery:
// until the old topic releases the entity, neither Home Assistant nor the
// library lets the device payload take it over.
func TestMQTTDiscoveryMigration(t *testing.T) {
	e := newMQTTTestEnv(t)
	oldCommands := e.commands(t, e.fill("PREFIX/old/set"))
	newCommands := e.commands(t, e.fill("PREFIX/hub/set"))
	oldTopic := e.fill("homeassistant/switch/PREFIX/relay/config")
	e.retain(t, oldTopic, e.fill(`{"name":"PREFIX relay","uniq_id":"PREFIX_hub_relay","cmd_t":"PREFIX/old/set","dev":{"ids":"PREFIX_hub","name":"PREFIX hub"}}`))
	relay := e.findEntity(t, "switch")
	id := e.fill("PREFIX/relay")
	e.toggle(t, relay, oldCommands)
	e.controls(t, id, oldCommands)

	e.retain(t, e.fill("homeassistant/device/PREFIX/config"), e.fill(deviceAnnouncement))
	// The meter shows the device payload has been processed.
	e.findEntity(t, "sensor")
	e.toggle(t, relay, oldCommands)
	e.controls(t, id, oldCommands)
	require.Empty(t, newCommands)

	require.NoError(t, e.mqtt.Publish(e.ctx, oldTopic, []byte(`{"migrate_discovery": true}`), 1, true))
	time.Sleep(2 * time.Second)
	// The release unloads the entity; the retained device payload is
	// published again, as a migrating integration does.
	require.NoError(t, e.mqtt.Publish(e.ctx, e.fill("homeassistant/device/PREFIX/config"), []byte(e.fill(deviceAnnouncement)), 1, true))
	require.NoError(t, e.mqtt.Publish(e.ctx, oldTopic, nil, 1, true))
	e.retain(t, e.fill("PREFIX/shared/state"), "OFF")
	e.waitState(t, relay, stateIs("off"), "the migrated switch should be back")
	e.toggle(t, relay, newCommands)
	e.controls(t, id, newCommands)
	require.Empty(t, oldCommands)
}

// A "~" at the root of a device payload is not shared with the components:
// Home Assistant refuses the whole payload, and so does the library.
func TestMQTTDeviceDiscoveryRejectsARootBase(t *testing.T) {
	e := newMQTTTestEnv(t)
	payload := e.fill(`{"~":"PREFIX","dev":{"ids":"PREFIX_bad","name":"PREFIX bad"},"o":{"name":"homeassistant-go"},
	  "cmps":{"relay":{"p":"switch","name":"PREFIX bad relay","uniq_id":"PREFIX_bad_relay","cmd_t":"~/set"}}}`)
	_, err := mqtt.ExpandDeviceDiscovery([]byte(payload))
	require.Error(t, err)

	e.retain(t, e.fill("homeassistant/device/PREFIX_bad/config"), payload)
	require.Eventually(t, func() bool {
		log, err := e.rest.GetErrorLog(context.Background())
		return err == nil && strings.Contains(log, e.fill("Invalid MQTT device discovery payload for PREFIX_bad"))
	}, 20*time.Second, 500*time.Millisecond, "Home Assistant should log the refusal")
	states, err := e.rest.GetStates(context.Background())
	require.NoError(t, err)
	for _, state := range states {
		assert.NotContains(t, state.EntityID, strings.ReplaceAll(e.prefix, "-", "_"))
	}
}
