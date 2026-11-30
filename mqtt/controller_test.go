package mqtt_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/domains/cover"
	"github.com/taumatix/homeassistant-go/domains/number"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/entity"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// discovered announces a discovery config, as a device would, and returns the
// broker and a client controlling it.
func discovered(t *testing.T, component, object, config string) (*mqtttest.Broker, *mqtt.Client) {
	t.Helper()
	broker := mqtttest.New(t)
	client := mqtt.ConnectClient(t, broker, mqtt.V5, "controller")
	broker.Publish(t, "homeassistant/"+component+"/"+object+"/config", config, true)
	return broker, client
}

type change[S any] struct{ old, new *S }

type stateful[S any] interface {
	State(context.Context) (*S, error)
}

// watch subscribes to an entity and returns a function publishing a state
// message and returning the change it caused.
func watch[A any](t *testing.T, broker *mqtttest.Broker, handle entity.Handle[A]) func(topic, payload string) change[entity.State[A]] {
	t.Helper()
	changes := make(chan change[entity.State[A]], 16)
	_, err := handle.Subscribe(t.Context(), func(old, new *entity.State[A]) {
		changes <- change[entity.State[A]]{old, new}
	})
	require.NoError(t, err)
	return func(topic, payload string) change[entity.State[A]] {
		t.Helper()
		broker.Publish(t, topic, payload, false)
		select {
		case c := <-changes:
			return c
		case <-time.After(10 * time.Second):
			t.Fatalf("no state change for %s %s", topic, payload)
			return change[entity.State[A]]{}
		}
	}
}

// awaitState polls until the entity state is want: messages arrive after the
// subscription is acknowledged.
func awaitState[S any](t *testing.T, handle stateful[S], state func(*S) string, want string) *S {
	t.Helper()
	var current *S
	require.Eventually(t, func() bool {
		var err error
		current, err = handle.State(context.Background())
		require.NoError(t, err)
		return state(current) == want
	}, 10*time.Second, 20*time.Millisecond)
	return current
}

// publishAfterIgnored publishes on a topic that must change nothing, then on a
// watched one, and returns the first change that follows.
func publishAfterIgnored[A any](t *testing.T, broker *mqtttest.Broker, publish func(topic, payload string) change[entity.State[A]], ignored, watched, payload string) change[entity.State[A]] {
	t.Helper()
	broker.Publish(t, ignored, "heat", false)
	time.Sleep(200 * time.Millisecond)
	return publish(watched, payload)
}

func TestClimateStateSkipsTemplatedTopics(t *testing.T) {
	broker, client := discovered(t, "climate", "living_room", `{
		"mode_state_topic": "hvac/mode/state",
		"fan_mode_state_topic": "hvac/fan_mode/state",
		"fan_mode_state_template": "{{ value_json.fan }}",
		"current_temperature_topic": "hvac/current_temperature"}`)
	publish := watch(t, broker, climate.Get(client, "living_room").Handle)

	changed := publishAfterIgnored(t, broker, publish, "hvac/fan_mode/state", "hvac/current_temperature", "20")

	assert.Nil(t, changed.old, "the templated topic must not have counted as a first message")
	assert.Nil(t, changed.new.Attributes.FanMode)
	assert.Equal(t, 20.0, *changed.new.Attributes.CurrentTemperature)
	assert.Equal(t, "heat", publish("hvac/mode/state", "heat").new.State)
}

// A config-wide value_template disables every untemplated state topic.
func TestClimateStateSkipsEveryTopicUnderAValueTemplate(t *testing.T) {
	broker, client := discovered(t, "climate", "living_room", `{
		"mode_state_topic": "hvac/mode/state",
		"current_temperature_topic": "hvac/current_temperature",
		"value_template": "{{ value }}"}`)
	handle := climate.Get(client, "living_room")
	_, err := handle.State(t.Context())
	require.NoError(t, err)

	broker.Publish(t, "hvac/mode/state", "heat", false)
	broker.Publish(t, "hvac/current_temperature", "20", false)
	time.Sleep(300 * time.Millisecond)

	state, err := handle.State(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "unknown", state.State)
	assert.Nil(t, state.Attributes.CurrentTemperature)
}

func TestClimateStateIsAssembledFromItsTopics(t *testing.T) {
	broker, client := discovered(t, "climate", "living_room", `{
		"modes": ["off", "heat"], "fan_modes": ["low", "high"], "min_temp": 7, "max_temp": 35,
		"mode_state_topic": "hvac/mode/state",
		"fan_mode_state_topic": "hvac/fan_mode/state",
		"temperature_state_topic": "hvac/temperature/state",
		"current_temperature_topic": "hvac/current_temperature"}`)
	handle := climate.Get(client, "living_room")
	initial, err := handle.State(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "unknown", initial.State)
	assert.Equal(t, []climate.HVACMode{climate.HVACModeOff, climate.HVACModeHeat}, initial.Attributes.HVACModes)
	assert.Equal(t, 7.0, initial.Attributes.MinTemp)
	publish := watch(t, broker, handle.Handle)

	first := publish("hvac/mode/state", "heat")
	assert.Nil(t, first.old, "old state must be nil on the first callback")
	assert.Equal(t, "heat", first.new.State)
	assert.Equal(t, climate.HVACModeHeat, climate.HVACModeOf(first.new))

	temperature := publish("hvac/temperature/state", "21.5")
	require.NotNil(t, temperature.old)
	assert.Nil(t, temperature.old.Attributes.TargetTemperature)
	assert.Equal(t, "heat", temperature.old.State)
	assert.Equal(t, 21.5, *temperature.new.Attributes.TargetTemperature)

	fan := publish("hvac/fan_mode/state", "low")
	assert.Nil(t, fan.old.Attributes.FanMode)
	assert.Equal(t, "low", *fan.new.Attributes.FanMode)
	// the previous snapshot is not mutated by later updates
	assert.Equal(t, 21.5, *fan.old.Attributes.TargetTemperature)

	assert.Equal(t, "unknown", publish("hvac/mode/state", "None").new.State)
}

func TestMQTTClimateRequiresConnection(t *testing.T) {
	c := mqtt.NewClient()

	_, err := climate.List(t.Context(), c)
	assert.ErrorContains(t, err, "MQTT connection not established")

	err = climate.Get(c, "living_room").SetFanMode(t.Context(), climate.FanModeLow)
	assert.ErrorContains(t, err, "MQTT connection not established")
}

// The ON/OFF state topic maps the configured payloads onto the entity state.
func TestSwitchStateMapsPayloads(t *testing.T) {
	broker, client := discovered(t, "switch", "plug", `{"state_topic": "plug/state", "state_on": "yes", "state_off": "no"}`)
	publish := watch(t, broker, switches.Get(client, "plug").Handle)

	assert.Equal(t, "on", publish("plug/state", "yes").new.State)
	assert.Equal(t, "off", publish("plug/state", "no").new.State)
	assert.Equal(t, "wat", publish("plug/state", "WAT").new.State)
}

// A sensor's state topic mirrors the entity state verbatim.
func TestSensorStateIsThePayload(t *testing.T) {
	broker, client := discovered(t, "sensor", "temperature", `{"state_topic": "room/temperature"}`)
	publish := watch(t, broker, sensor.Get(client, "temperature").Handle)

	assert.Equal(t, "22.5", publish("room/temperature", "22.5").new.State)
}

func TestSensorStateSkipsATemplatedTopic(t *testing.T) {
	broker, client := discovered(t, "sensor", "temperature", `{"state_topic": "room/temperature", "value_template": "{{ value_json.t }}"}`)
	handle := sensor.Get(client, "temperature")
	_, err := handle.State(t.Context())
	require.NoError(t, err)

	broker.Publish(t, "room/temperature", "22.5", false)
	time.Sleep(300 * time.Millisecond)

	state, err := handle.State(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "unknown", state.State, "templated state topics cannot be decoded client-side")
}

// For number, select and text the entity state is the value itself.
func TestNumberStateIsTheValue(t *testing.T) {
	broker, client := discovered(t, "number", "target", `{"state_topic": "target/state"}`)
	handle := number.Get(client, "target")
	_, err := handle.State(t.Context())
	require.NoError(t, err)

	broker.Publish(t, "target/state", "42.5", false)

	awaitState(t, handle, func(s *number.State) string { return s.State }, "42.5")
}

// The cover's position topic does not follow the usual naming and carries an
// integer.
func TestCoverPositionAndStateTopics(t *testing.T) {
	broker, client := discovered(t, "cover", "shutter", `{"state_topic": "shutter/state", "position_topic": "shutter/position"}`)
	publish := watch(t, broker, cover.Get(client, "shutter").Handle)

	position := publish("shutter/position", "42")
	require.NotNil(t, position.new.Attributes.CurrentCoverPosition)
	assert.Equal(t, 42, *position.new.Attributes.CurrentCoverPosition)
	assert.Equal(t, "open", publish("shutter/state", "OPEN").new.State)
}

// Numbers travel without trailing zeros.
func TestFormatNumber(t *testing.T) {
	assert.Equal(t, "21.5", entity.FormatNumber(21.5))
	assert.Equal(t, "21", entity.FormatNumber(21))
}
