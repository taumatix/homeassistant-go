package mqtt_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/light"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// A controller reads what a third party announced in the short forms, through
// the same calls as for any other entity, and can command it.
func TestClientReadsShortDiscoveryForms(t *testing.T) {
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			broker := mqtttest.New(t)
			broker.Publish(t, "homeassistant/light/shortform/config",
				`{"~":"short","uniq_id":"short_1","cmd_t":"~/set","stat_t":"~/state"}`, true)
			broker.Publish(t, "homeassistant/device/hub/config",
				`{"dev":{"ids":"hub"},"o":{"name":"app"},"stat_t":"hub/state","cmps":{
				  "lamp":{"p":"light","uniq_id":"hub_lamp","cmd_t":"hub/lamp/set"},
				  "temp":{"p":"sensor","uniq_id":"hub_temp","unit_of_meas":"°C"}}}`, true)
			controller := mqtt.ConnectClient(t, broker, version, "controller")

			lights, err := light.List(ctx, controller)
			require.NoError(t, err)
			require.Len(t, lights, 2)
			assert.Equal(t, "hub/lamp", lights[0].ID())
			assert.Equal(t, "shortform", lights[1].ID())
			// The sensors come from the device payload, which the client has
			// been subscribed to since the lights were listed.
			sensors, err := sensor.List(ctx, controller)
			require.NoError(t, err)
			require.Len(t, sensors, 1)
			assert.Equal(t, "hub/temp", sensors[0].ID())

			require.NoError(t, light.Get(controller, "short_1").TurnOn(ctx))
			require.NoError(t, light.Get(controller, "hub/lamp").TurnOn(ctx))
			assert.NotEmpty(t, broker.Await(t, "short/set"))
			assert.NotEmpty(t, broker.Await(t, "hub/lamp/set"))
		})
	}
}

// A subscription the broker refuses is asked for again on the next use.
func TestDiscoverySubscribesAgainAfterAFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	broker := mqtttest.New(t)
	broker.Publish(t, "homeassistant/device/hub/config",
		`{"dev":{"ids":"hub"},"o":{"name":"app"},"cmps":{"lamp":{"p":"light","uniq_id":"hub_lamp"}}}`, true)
	broker.DenySubscribe("homeassistant/device/+/config")
	controller := mqtt.ConnectClient(t, broker, mqtt.ProtocolVersions[0], "controller")

	_, err := light.List(ctx, controller)
	require.Error(t, err)

	broker.AllowSubscribe("homeassistant/device/+/config")
	lights, err := light.List(ctx, controller)
	require.NoError(t, err)
	require.Len(t, lights, 1)
	assert.Equal(t, "hub/lamp", lights[0].ID())
}
