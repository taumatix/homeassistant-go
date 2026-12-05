package mqtt

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

type failingAuthenticator struct{}

func (failingAuthenticator) GetAuthentication(context.Context) (*AuthenticationData, error) {
	return nil, errors.New("token service unreachable")
}

// An authenticator that fails must fail the attempt. Over 3.1.1 the
// credentials were dropped instead, and a broker admitting anonymous clients
// accepted the connection under no identity at all.
func TestFailingAuthenticatorDoesNotConnectAnonymously(t *testing.T) {
	for _, tc := range []struct {
		name   string
		broker func(t *testing.T) *mqtttest.Broker
		tls    bool
	}{
		{"tcp", func(t *testing.T) *mqtttest.Broker { return mqtttest.New(t) }, false},
		{"tls", nil, true},
	} {
		for _, version := range protocolVersions {
			t.Run(tc.name+"/"+protocolName(version), func(t *testing.T) {
				var broker *mqtttest.Broker
				var options []Option
				if tc.tls {
					p := generatePKI(t)
					broker = mqtttest.NewTLS(t, p.ServerTLS(false))
					options = append(options, WithTLSConfig(clientTLS(t, p, nil)))
				} else {
					broker = tc.broker(t)
				}
				err := connectErr(t, broker, version, failingAuthenticator{}, options...)
				require.Error(t, err)
				assert.ErrorContains(t, err, "token service unreachable")
				assert.False(t, broker.ReceivedConnect("probe"), "a CONNECT without the credentials reached the broker")
			})
		}
	}
}

// The next attempt asks again, so an authenticator that recovers connects.
func TestAuthenticatorRecoveryConnects(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			broker.RequireCredentials("ha", "s3cret")
			auth := &recoveringAuthenticator{failures: 1}

			c := NewClient(WithBroker(broker.URL()), WithClientID("probe"), WithProtocolVersion(version))
			// paho.mqtt.golang retries after ConnectRetryInterval, 30s by default.
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			require.NoError(t, c.Connect(ctx, auth))
			t.Cleanup(func() { _ = c.Close(context.Background()) })
			assert.Equal(t, "ha", broker.Username(t, "probe"))
		})
	}
}

type recoveringAuthenticator struct{ failures int }

func (a *recoveringAuthenticator) GetAuthentication(context.Context) (*AuthenticationData, error) {
	if a.failures > 0 {
		a.failures--
		return nil, errors.New("not yet")
	}
	return &AuthenticationData{Username: "ha", Password: "s3cret"}, nil
}
