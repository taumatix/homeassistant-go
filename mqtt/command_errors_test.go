package mqtt_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// A command callback has no caller to return its error to, so it must reach
// WithOnError, and the ctx it receives must end when the client closes.
func TestCommandCallbackErrorReachesOnErrorAndCtxEndsOnClose(t *testing.T) {
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			failures := make(chan error, 1)
			client := mqtt.ConnectClient(t, broker, version, "device", mqtt.WithOnError(func(err error) { failures <- err }))
			homeAssistant := mqtt.ConnectClient(t, broker, version, "homeassistant")

			errBoom := errors.New("boom")
			ctxs := make(chan context.Context, 1)
			device, err := switches.NewDevice(context.Background(), client, "plug")
			require.NoError(t, err)
			device.OnPowerCommand(func(ctx context.Context, on bool) error {
				ctxs <- ctx
				return errBoom
			})

			require.NoError(t, homeAssistant.Publish(context.Background(), device.Config().CommandTopic, []byte("ON"), 1, false))

			select {
			case err := <-failures:
				assert.ErrorIs(t, err, errBoom)
			case <-time.After(10 * time.Second):
				t.Fatal("timed out waiting for the callback error on WithOnError")
			}
			ctx := <-ctxs
			require.NoError(t, ctx.Err(), "ctx must be live while the client is connected")

			require.NoError(t, client.Close(context.Background()))

			assert.ErrorIs(t, ctx.Err(), context.Canceled)
		})
	}
}
