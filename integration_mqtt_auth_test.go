//go:build integration

package ha_test

import (
	"context"
	"crypto/tls"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/mqtt"

	hatest "github.com/taumatix/homeassistant-go/internal/test"
)

var authProtocols = map[string]mqtt.ProtocolVersion{"v5": mqtt.V5, "v311": mqtt.V311}

// mosquittoTLS is what a user of a broker with a private CA writes. The
// certificate is for localhost; naming it keeps the test working when the
// broker is reached through another address (a remote Docker host).
func mosquittoTLS(t *testing.T, client string) *tls.Config {
	t.Helper()
	dir := hatest.CertsDir()
	cert, key := "", ""
	if client != "" {
		cert, key = filepath.Join(dir, client+".crt"), filepath.Join(dir, client+".key")
	}
	cfg, err := mqtt.LoadTLSConfig(filepath.Join(dir, "ca.crt"), cert, key)
	require.NoError(t, err)
	cfg.ServerName = "localhost"
	return cfg
}

func connectTo(t *testing.T, ctx context.Context, broker string, version mqtt.ProtocolVersion, auth mqtt.AuthenticatorInterface, options ...mqtt.Option) (*mqtt.Client, error) {
	t.Helper()
	c := mqtt.NewClient(append([]mqtt.Option{mqtt.WithBroker(broker), mqtt.WithProtocolVersion(version)}, options...)...)
	err := c.Connect(ctx, auth)
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c, err
}

// A device reaches Home Assistant through Mosquitto with each kind of
// authentication, on both protocol versions: Mosquitto (OpenSSL, its own
// password file) is the independent judge of the handshake, and Home
// Assistant, connected on the plain listener, shows the state the device
// published.
func TestMQTTAuthenticationReachesHomeAssistant(t *testing.T) {
	h := hatest.Start(t)
	password := mqtt.Credentials{Username: hatest.MQTTUsername, Password: hatest.MQTTPassword}

	cases := []struct {
		name    string
		broker  string
		auth    mqtt.AuthenticatorInterface
		options []mqtt.Option
	}{
		{"password", h.BrokerURL, password, nil},
		{"password over websocket", h.WebSocketBrokerURL, password, nil},
		{"mtls and password", h.MTLSPasswordBrokerURL, password, []mqtt.Option{mqtt.WithTLSConfig(mosquittoTLS(t, "client"))}},
		{"mtls", h.MTLSBrokerURL, nil, []mqtt.Option{mqtt.WithTLSConfig(mosquittoTLS(t, "client"))}},
	}
	for _, c := range cases {
		for versionName, version := range authProtocols {
			t.Run(c.name+"/"+versionName, func(t *testing.T) {
				e := newMQTTTestEnv(t)
				client, err := connectTo(t, e.ctx, c.broker, version, c.auth, c.options...)
				require.NoError(t, err)
				e.mqtt = client

				stateTopic := e.prefix + "/sensor/state"
				e.publishDiscovery(t, ha.ObjectRef{Component: "sensor", NodeID: e.prefix, ObjectID: "secured"}, &sensor.Config{
					Name:       ha.P(e.prefix + " secured"),
					UniqueId:   ha.P(e.prefix + "_secured"),
					StateTopic: stateTopic,
					Device:     e.device(),
				})
				entityID := e.findEntity(t, "sensor")
				e.retain(t, stateTopic, "42")
				e.waitState(t, entityID, func(s *api.StateEntry) bool { return s.State == "42" }, "the state published over the secured connection should reach Home Assistant")
			})
		}
	}
}

type failingAuthenticator struct{}

func (failingAuthenticator) GetAuthentication(context.Context) (*mqtt.AuthenticationData, error) {
	return nil, errors.New("token service unreachable")
}

// An authenticator that fails must not leave the client connecting with no
// credentials, which a listener admitting anonymous clients would accept.
// Over 3.1.1 it did. tcp and ws reach the network through different paths
// of paho.mqtt.golang, so both are driven.
func TestMQTTFailingAuthenticatorNeverConnectsAnonymously(t *testing.T) {
	h := hatest.Start(t)
	for transport, broker := range map[string]string{"tcp": h.BrokerURL, "ws": h.WebSocketBrokerURL} {
		for versionName, version := range authProtocols {
			t.Run(transport+"/"+versionName, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_, err := connectTo(t, ctx, broker, version, failingAuthenticator{})
				require.Error(t, err, "connected although the authenticator failed")
				assert.ErrorContains(t, err, "token service unreachable")
			})
		}
	}
}

// Mosquitto refuses each of these, and Connect says why rather than only
// that its deadline passed.
func TestMQTTAuthenticationRefusals(t *testing.T) {
	h := hatest.Start(t)
	password := mqtt.Credentials{Username: hatest.MQTTUsername, Password: hatest.MQTTPassword}
	wrong := mqtt.Credentials{Username: hatest.MQTTUsername, Password: "wrong"}

	cases := []struct {
		name    string
		broker  string
		auth    mqtt.AuthenticatorInterface
		options []mqtt.Option
	}{
		{"wrong password", h.BrokerURL, wrong, nil},
		{"no client certificate", h.MTLSPasswordBrokerURL, password, []mqtt.Option{mqtt.WithTLSConfig(mosquittoTLS(t, ""))}},
		{"untrusted client certificate", h.MTLSBrokerURL, nil, []mqtt.Option{mqtt.WithTLSConfig(mosquittoTLS(t, "untrusted"))}},
		{"certificate without the password", h.MTLSPasswordBrokerURL, nil, []mqtt.Option{mqtt.WithTLSConfig(mosquittoTLS(t, "client"))}},
		{"certificate with a wrong password", h.MTLSPasswordBrokerURL, wrong, []mqtt.Option{mqtt.WithTLSConfig(mosquittoTLS(t, "client"))}},
		{"broker not verified", h.MTLSBrokerURL, nil, []mqtt.Option{mqtt.WithTLSConfig(&tls.Config{ServerName: "localhost"})}},
	}
	for _, c := range cases {
		for versionName, version := range authProtocols {
			t.Run(c.name+"/"+versionName, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_, err := connectTo(t, ctx, c.broker, version, c.auth, c.options...)
				require.Error(t, err)
				assert.ErrorIs(t, err, context.DeadlineExceeded)
				assert.ErrorContains(t, err, "last attempt:", "Connect should carry the broker's reason")
				t.Log(err)
			})
		}
	}
}
