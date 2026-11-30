package mqtt_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/update"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// Home Assistant rejects an update config without state_topic, so NewDevice
// must announce one and ReportState must publish the JSON document there.
func TestNewUpdateAnnouncesStateTopicAndReportsState(t *testing.T) {
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			client := mqtt.ConnectClient(t, broker, version, "device")
			ctx := context.Background()

			device, err := update.NewDevice(ctx, client, "firmware")
			require.NoError(t, err)

			var fields map[string]any
			require.NoError(t, json.Unmarshal([]byte(broker.Await(t, "homeassistant/update/firmware/config")), &fields))
			assert.Equal(t, "homeassistant-go/update/firmware/state", fields["state_topic"])

			document := `{"installed_version":"1.0","latest_version":"1.1"}`
			require.NoError(t, device.ReportState(ctx, document))
			assert.Equal(t, document, broker.Await(t, "homeassistant-go/update/firmware/state"))
		})
	}
}

func TestNewUpdateStateTopicIsOverridable(t *testing.T) {
	_, client := served(t)

	device, err := update.NewDevice(t.Context(), client, "firmware", update.WithConfig(func(config *update.Config) {
		config.StateTopic = "custom/state"
	}))

	require.NoError(t, err)
	assert.Equal(t, "custom/state", device.Config().StateTopic)
}
