package mqtt

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// TestProtocolVersionOnTheWire is the test that must fail before
// WithProtocolVersion exists and pass after: it asserts what an independent
// broker implementation observed in the CONNECT packet's protocol version
// byte, not that homeassistant-go's own code agrees with itself. mochi-mqtt rejects
// anything it does not recognise as a valid MQTT protocol level, so a wrong
// byte here would fail to connect at all rather than silently connecting as
// the wrong version.
func TestProtocolVersionOnTheWire(t *testing.T) {
	tests := []struct {
		name    string
		options []Option
		want    byte
	}{
		{"no option defaults to v5", nil, 5},
		{"explicit v5", []Option{WithProtocolVersion(V5)}, 5},
		{"explicit v311", []Option{WithProtocolVersion(V311)}, 4},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			broker := mqtttest.New(t)
			clientID := "wire-probe"
			options := append([]Option{WithBroker(broker.URL()), WithClientID(clientID)}, test.options...)

			c := NewClient(options...)
			require.NoError(t, c.Connect(context.Background(), nil))
			t.Cleanup(func() { _ = c.Close(context.Background()) })

			assert.Equal(t, test.want, broker.ProtocolVersion(t, clientID))
		})
	}
}
