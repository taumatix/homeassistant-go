package mqtt_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

func TestCancellingConnectCtxDoesNotBreakShutdownPublish(t *testing.T) {
	// Connect's ctx used to be the connection's lifetime: cancelling it (a
	// timeout around Connect, a signal context) tore the connection down, and
	// the offline availability a device publishes on Close then waited on
	// autopaho's reconnect backoff and never landed.
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			connectCtx, cancel := context.WithCancel(context.Background())
			c := mqtt.NewClient(mqtt.WithBroker(broker.URL()), mqtt.WithClientID("ha-lifecycle-"+mqtt.ProtocolName(version)), mqtt.WithProtocolVersion(version))
			require.NoError(t, c.Connect(connectCtx, nil))

			sw, err := switches.NewDevice(context.Background(), c, "lamp")
			require.NoError(t, err)
			availability := *sw.Config().AvailabilityTopic
			broker.AwaitPayload(t, availability, "online")

			done := c.Done()
			cancel()
			time.Sleep(100 * time.Millisecond)
			select {
			case <-done:
				t.Fatal("cancelling Connect's ctx ended the connection")
			default:
			}

			shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			require.NoError(t, sw.Close(shutdown))
			broker.AwaitPayload(t, availability, "offline")
			require.NoError(t, c.Close(shutdown))
			<-done
		})
	}
}
