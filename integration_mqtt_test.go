//go:build integration

package ha_test

import (
	"context"
	"fmt"
	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/domains/binarysensor"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/domains/cover"
	"github.com/taumatix/homeassistant-go/domains/light"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	hatest "github.com/taumatix/homeassistant-go/internal/test"
)

// mqttTestEnv wires a REST client and a connected MQTT client with a unique
// per-run topic and naming prefix so retained messages from earlier runs can
// never interfere.
type mqttTestEnv struct {
	rest   *api.Client
	mqtt   *mqtt.Client
	prefix string
	ctx    context.Context
}

func newMQTTTestEnv(t *testing.T) *mqttTestEnv {
	t.Helper()
	h := hatest.Start(t)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	mqtt := mqtt.NewClient(mqtt.WithBroker(h.BrokerURL))
	require.NoError(t, mqtt.Connect(ctx, nil))
	t.Cleanup(func() { mqtt.Close(context.Background()) })

	return &mqttTestEnv{
		rest:   api.NewClient(api.WithAuthToken(h.Token), api.WithBaseURL(h.BaseURL)),
		mqtt:   mqtt,
		prefix: "homeassistant-go" + strings.ReplaceAll(uuid.NewString()[:8], "-", ""),
		ctx:    ctx,
	}
}

// publishDiscovery publishes the discovery config and removes it (and the
// entity) again when the test finishes.
func (e *mqttTestEnv) publishDiscovery(t *testing.T, ref ha.ObjectRef, schema ha.MQTTDiscoverySchema) {
	t.Helper()
	require.NoError(t, e.mqtt.PublishDiscovery(e.ctx, ref, schema, "homeassistant"))
	t.Cleanup(func() {
		configTopic, err := ref.ConfigTopic("homeassistant")
		if err == nil {
			e.mqtt.Publish(e.ctx, configTopic, nil, 1, true)
		}
	})
}

// retain publishes a retained state payload and clears it on cleanup.
func (e *mqttTestEnv) retain(t *testing.T, topic string, payload string) {
	t.Helper()
	require.NoError(t, e.mqtt.Publish(e.ctx, topic, []byte(payload), 1, true))
	t.Cleanup(func() { e.mqtt.Publish(e.ctx, topic, nil, 1, true) })
}

// commands subscribes to an MQTT command topic and returns a channel receiving
// the raw payloads Home Assistant publishes on it.
func (e *mqttTestEnv) commands(t *testing.T, topic string) <-chan string {
	t.Helper()
	received := make(chan string, 16)
	subscription, err := e.mqtt.Subscribe(e.ctx, topic, func(message mqtt.Message) error {
		received <- string(message.Payload)
		return nil
	})
	require.NoError(t, err)
	t.Cleanup(func() { e.mqtt.Unsubscribe(e.ctx, subscription) })
	return received
}

func waitCommand(t *testing.T, commands <-chan string) string {
	t.Helper()
	select {
	case command := <-commands:
		return command
	case <-time.After(20 * time.Second):
		t.Fatal("timed out waiting for a command from Home Assistant")
		return ""
	}
}

// findEntity waits for the discovered entity of the given domain carrying the
// run prefix in its entity id.
func (e *mqttTestEnv) findEntity(t *testing.T, domain string) string {
	t.Helper()
	entityID := ""
	// Home Assistant slugifies names into entity ids, and an entity id has no hyphen.
	slug := strings.ReplaceAll(e.prefix, "-", "_")
	require.Eventually(t, func() bool {
		states, err := e.rest.GetStates(context.Background())
		if err != nil {
			return false
		}
		for _, state := range states {
			if strings.HasPrefix(state.EntityID, domain+".") && strings.Contains(state.EntityID, slug) {
				entityID = state.EntityID
				return true
			}
		}
		return false
	}, 30*time.Second, 250*time.Millisecond, "MQTT discovery should create a %s entity with prefix %s", domain, e.prefix)
	return entityID
}

func (e *mqttTestEnv) waitState(t *testing.T, entityID string, predicate func(*api.StateEntry) bool, message string) *api.StateEntry {
	t.Helper()
	var last *api.StateEntry
	require.Eventually(t, func() bool {
		state, err := e.rest.GetState(context.Background(), entityID)
		if err != nil {
			return false
		}
		last = state
		return predicate(state)
	}, 20*time.Second, 250*time.Millisecond, "%s (entity %s, last state %+v)", message, entityID, last)
	return last
}

func (e *mqttTestEnv) device() *ha.MQTTDeviceDetails {
	return &ha.MQTTDeviceDetails{
		Identifiers:  []string{e.prefix + "_device"},
		Name:         e.prefix + " device",
		Manufacturer: "homeassistant-go",
		Model:        "integration-test",
		SwVersion:    "1.0.0",
	}
}

func TestMQTTSensor(t *testing.T) {
	e := newMQTTTestEnv(t)
	stateTopic := e.prefix + "/sensor/state"

	e.publishDiscovery(t, ha.ObjectRef{Component: "sensor", NodeID: e.prefix, ObjectID: "temperature"}, &sensor.Config{
		Name:              ha.P(e.prefix + " temperature"),
		UniqueId:          ha.P(e.prefix + "_temperature"),
		StateTopic:        stateTopic,
		UnitOfMeasurement: ha.P("°C"),
		DeviceClass:       sensor.DeviceClassTemperature,
		Device:            e.device(),
	})
	entityID := e.findEntity(t, "sensor")

	e.retain(t, stateTopic, "22.5")
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "22.5" }, "sensor state should follow the published payload")

	require.NoError(t, e.mqtt.Publish(e.ctx, stateTopic, []byte("23.1"), 1, true))
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "23.1" }, "sensor state should update")
}

func TestMQTTBinarySensor(t *testing.T) {
	e := newMQTTTestEnv(t)
	stateTopic := e.prefix + "/binary_sensor/state"

	e.publishDiscovery(t, ha.ObjectRef{Component: "binary_sensor", NodeID: e.prefix, ObjectID: "motion"}, &binarysensor.Config{
		Name:        ha.P(e.prefix + " motion"),
		UniqueId:    ha.P(e.prefix + "_motion"),
		StateTopic:  stateTopic,
		DeviceClass: binarysensor.DeviceClassMotion,
		Device:      e.device(),
	})
	entityID := e.findEntity(t, "binary_sensor")

	e.retain(t, stateTopic, "ON")
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "on" }, "binary sensor should be on")

	require.NoError(t, e.mqtt.Publish(e.ctx, stateTopic, []byte("OFF"), 1, true))
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "off" }, "binary sensor should be off")
}

func TestMQTTSwitch(t *testing.T) {
	e := newMQTTTestEnv(t)
	stateTopic := e.prefix + "/switch/state"
	commandTopic := e.prefix + "/switch/set"
	commands := e.commands(t, commandTopic)

	e.publishDiscovery(t, ha.ObjectRef{Component: "switch", NodeID: e.prefix, ObjectID: "power"}, &switches.Config{
		Name:         ha.P(e.prefix + " power"),
		UniqueId:     ha.P(e.prefix + "_power"),
		StateTopic:   &stateTopic,
		CommandTopic: commandTopic,
		Device:       e.device(),
	})
	entityID := e.findEntity(t, "switch")

	// device -> HA: state publication
	e.retain(t, stateTopic, "ON")
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "on" }, "switch should be on")

	// HA -> device: command, then device confirms via the state topic
	_, err := e.rest.CallService(context.Background(), "switch", "turn_off", map[string]any{"entity_id": entityID})
	require.NoError(t, err)
	require.Equal(t, "OFF", waitCommand(t, commands))

	require.NoError(t, e.mqtt.Publish(e.ctx, stateTopic, []byte("OFF"), 1, true))
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "off" }, "switch should be off after the command round trip")
}

func TestMQTTLight(t *testing.T) {
	e := newMQTTTestEnv(t)
	stateTopic := e.prefix + "/light/state"
	commandTopic := e.prefix + "/light/set"
	brightnessStateTopic := e.prefix + "/light/brightness"
	brightnessCommandTopic := e.prefix + "/light/brightness/set"
	commands := e.commands(t, commandTopic)
	brightnessCommands := e.commands(t, brightnessCommandTopic)

	e.publishDiscovery(t, ha.ObjectRef{Component: "light", NodeID: e.prefix, ObjectID: "lamp"}, &light.Config{
		Name:                   ha.P(e.prefix + " lamp"),
		UniqueId:               ha.P(e.prefix + "_lamp"),
		StateTopic:             &stateTopic,
		CommandTopic:           commandTopic,
		BrightnessStateTopic:   &brightnessStateTopic,
		BrightnessCommandTopic: &brightnessCommandTopic,
		Device:                 e.device(),
	})
	entityID := e.findEntity(t, "light")

	// device -> HA
	e.retain(t, stateTopic, "ON")
	e.retain(t, brightnessStateTopic, "128")
	e.waitState(t, entityID, func(s *api.StateEntry) bool {
		brightness, ok := s.Attributes["brightness"].(float64)
		return s.State == "on" && ok && brightness == 128
	}, "light should be on at brightness 128")

	// HA -> device: turn_on with brightness
	_, err := e.rest.CallService(context.Background(), "light", "turn_on", map[string]any{"entity_id": entityID, "brightness": 200})
	require.NoError(t, err)
	require.Equal(t, "ON", waitCommand(t, commands))
	require.Equal(t, "200", waitCommand(t, brightnessCommands))

	require.NoError(t, e.mqtt.Publish(e.ctx, brightnessStateTopic, []byte("200"), 1, true))
	e.waitState(t, entityID, func(s *api.StateEntry) bool {
		brightness, ok := s.Attributes["brightness"].(float64)
		return s.State == "on" && ok && brightness == 200
	}, "light brightness should follow the command round trip")

	// HA -> device: turn_off
	_, err = e.rest.CallService(context.Background(), "light", "turn_off", map[string]any{"entity_id": entityID})
	require.NoError(t, err)
	require.Equal(t, "OFF", waitCommand(t, commands))

	require.NoError(t, e.mqtt.Publish(e.ctx, stateTopic, []byte("OFF"), 1, true))
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "off" }, "light should be off")
}

func TestMQTTCover(t *testing.T) {
	e := newMQTTTestEnv(t)
	commandTopic := e.prefix + "/cover/set"
	positionTopic := e.prefix + "/cover/position"
	setPositionTopic := e.prefix + "/cover/position/set"
	commands := e.commands(t, commandTopic)
	positionCommands := e.commands(t, setPositionTopic)

	e.publishDiscovery(t, ha.ObjectRef{Component: "cover", NodeID: e.prefix, ObjectID: "shutter"}, &cover.Config{
		Name:             ha.P(e.prefix + " shutter"),
		UniqueId:         ha.P(e.prefix + "_shutter"),
		CommandTopic:     &commandTopic,
		PositionTopic:    &positionTopic,
		SetPositionTopic: &setPositionTopic,
		Device:           e.device(),
	})
	entityID := e.findEntity(t, "cover")

	// device -> HA: position report
	e.retain(t, positionTopic, "100")
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "open" }, "cover should be open at position 100")

	// HA -> device: set position
	_, err := e.rest.CallService(context.Background(), "cover", "set_cover_position", map[string]any{"entity_id": entityID, "position": 50})
	require.NoError(t, err)
	require.Equal(t, "50", waitCommand(t, positionCommands))

	require.NoError(t, e.mqtt.Publish(e.ctx, positionTopic, []byte("50"), 1, true))
	e.waitState(t, entityID, func(s *api.StateEntry) bool {
		position, ok := s.Attributes["current_position"].(float64)
		return ok && position == 50
	}, "cover position should follow the command round trip")

	// HA -> device: close command
	_, err = e.rest.CallService(context.Background(), "cover", "close_cover", map[string]any{"entity_id": entityID})
	require.NoError(t, err)
	require.Equal(t, "CLOSE", waitCommand(t, commands))
}

func TestMQTTClimate(t *testing.T) {
	e := newMQTTTestEnv(t)
	modeStateTopic := e.prefix + "/climate/mode"
	modeCommandTopic := e.prefix + "/climate/mode/set"
	temperatureStateTopic := e.prefix + "/climate/temperature"
	temperatureCommandTopic := e.prefix + "/climate/temperature/set"
	currentTemperatureTopic := e.prefix + "/climate/current_temperature"
	modeCommands := e.commands(t, modeCommandTopic)
	temperatureCommands := e.commands(t, temperatureCommandTopic)

	e.publishDiscovery(t, ha.ObjectRef{Component: "climate", NodeID: e.prefix, ObjectID: "thermostat"}, &climate.Config{
		Name:                    ha.P(e.prefix + " thermostat"),
		UniqueId:                ha.P(e.prefix + "_thermostat"),
		ModeStateTopic:          &modeStateTopic,
		ModeCommandTopic:        &modeCommandTopic,
		TemperatureStateTopic:   &temperatureStateTopic,
		TemperatureCommandTopic: &temperatureCommandTopic,
		CurrentTemperatureTopic: &currentTemperatureTopic,
		Modes:                   []string{"off", "heat"},
		Device:                  e.device(),
	})
	entityID := e.findEntity(t, "climate")

	// device -> HA: mode and temperature reports
	e.retain(t, modeStateTopic, "heat")
	e.retain(t, currentTemperatureTopic, "21.5")
	e.waitState(t, entityID, func(s *api.StateEntry) bool {
		current, ok := s.Attributes["current_temperature"].(float64)
		return s.State == "heat" && ok && current == 21.5
	}, "climate should be heating with current temperature 21.5")

	// HA -> device: set target temperature
	_, err := e.rest.CallService(context.Background(), "climate", "set_temperature", map[string]any{"entity_id": entityID, "temperature": 23})
	require.NoError(t, err)
	target, parseErr := strconv.ParseFloat(waitCommand(t, temperatureCommands), 64)
	require.NoError(t, parseErr)
	require.Equal(t, 23.0, target)

	require.NoError(t, e.mqtt.Publish(e.ctx, temperatureStateTopic, []byte(fmt.Sprintf("%.1f", target)), 1, true))
	e.waitState(t, entityID, func(s *api.StateEntry) bool {
		temperature, ok := s.Attributes["temperature"].(float64)
		return ok && temperature == 23
	}, "climate target temperature should follow the command round trip")

	// HA -> device: switch mode off
	_, err = e.rest.CallService(context.Background(), "climate", "set_hvac_mode", map[string]any{"entity_id": entityID, "hvac_mode": "off"})
	require.NoError(t, err)
	require.Equal(t, "off", waitCommand(t, modeCommands))

	require.NoError(t, e.mqtt.Publish(e.ctx, modeStateTopic, []byte("off"), 1, true))
	e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "off" }, "climate should be off")
}
