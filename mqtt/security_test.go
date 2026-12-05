package mqtt

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/internal/testpki"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

func generatePKI(t *testing.T) *testpki.PKI {
	t.Helper()
	p, err := testpki.Generate(time.Hour)
	require.NoError(t, err)
	return p
}

// clientTLS is what a user writes: LoadTLSConfig over files on disk.
func clientTLS(t *testing.T, p *testpki.PKI, client *testpki.Pair) *tls.Config {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, p.WriteFiles(dir))
	cert, key := "", ""
	if client != nil {
		name := "client"
		if client == &p.Untrusted {
			name = "untrusted"
		}
		cert, key = filepath.Join(dir, name+".crt"), filepath.Join(dir, name+".key")
	}
	cfg, err := LoadTLSConfig(filepath.Join(dir, "ca.crt"), cert, key)
	require.NoError(t, err)
	return cfg
}

// connectErr connects and returns Connect's error, bounding a connection the
// broker refuses: both Paho clients retry until the dial context ends.
func connectErr(t *testing.T, broker *mqtttest.Broker, version ProtocolVersion, auth AuthenticatorInterface, options ...Option) error {
	t.Helper()
	c := NewClient(append([]Option{WithBroker(broker.URL()), WithClientID("probe"), WithProtocolVersion(version)}, options...)...)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := c.Connect(ctx, auth)
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return err
}

// The broker requires a client certificate signed by its CA. What it observed
// in the handshake, not the client's own configuration, is the evidence.
func TestMutualTLS(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			p := generatePKI(t)
			broker := mqtttest.NewTLS(t, p.ServerTLS(true))

			c := NewClient(WithBroker(broker.URL()), WithClientID("mtls"), WithProtocolVersion(version), WithTLSConfig(clientTLS(t, p, &p.Client)))
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			require.NoError(t, c.Connect(ctx, nil))
			t.Cleanup(func() { _ = c.Close(context.Background()) })

			cert := broker.PeerCertificate(t, "mtls")
			require.NotNil(t, cert, "the broker saw no client certificate")
			assert.Equal(t, testpki.ClientCommonName, cert.Subject.CommonName)

			require.NoError(t, c.Publish(ctx, "homeassistant-go/tls", []byte("over tls"), 1, false))
			broker.AwaitPayload(t, "homeassistant-go/tls", "over tls")
		})
	}
}

func TestMutualTLSRefusesAMissingOrUntrustedClientCertificate(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			p := generatePKI(t)
			broker := mqtttest.NewTLS(t, p.ServerTLS(true))

			// Go's client sends no certificate the broker's CertificateRequest
			// does not name an issuer of, so the untrusted one is also "required".
			// In TLS 1.3 the broker checks the client's certificate after the
			// client has finished its half of the handshake, so the client may
			// write its CONNECT into a connection the broker has already closed
			// before it reads the alert: the reason is the alert or the closed
			// connection, depending on timing (Linux in CI saw the second).
			for name, client := range map[string]*testpki.Pair{"none": nil, "untrusted": &p.Untrusted} {
				err := connectErr(t, broker, version, nil, WithTLSConfig(clientTLS(t, p, client)))
				assert.ErrorIs(t, err, context.DeadlineExceeded, name)
				require.Error(t, err)
				assert.Regexp(t, `last attempt: .*(tls: certificate required|broken pipe|connection reset by peer|EOF)`, err.Error(), name)
			}
		})
	}
}

// Without the private CA, the broker's certificate does not verify.
func TestTLSVerifiesTheBroker(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			p := generatePKI(t)
			broker := mqtttest.NewTLS(t, p.ServerTLS(false))

			assert.ErrorContains(t, connectErr(t, broker, version, nil), "tls: failed to verify certificate", "system roots do not trust the test CA")

			cfg, err := LoadTLSConfig("", "", "")
			require.NoError(t, err)
			cfg.RootCAs = p.CA.Pool()
			require.NoError(t, connectErr(t, broker, version, nil, WithTLSConfig(cfg)))
		})
	}
}

func TestCredentials(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			broker.RequireCredentials("ha", "s3cret")

			require.NoError(t, connectErr(t, broker, version, Credentials{Username: "ha", Password: "s3cret"}))
			assert.Equal(t, "ha", broker.Username(t, "probe"))
		})
	}
}

func TestWrongCredentialsAreRefused(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			broker.RequireCredentials("ha", "s3cret")

			// The CONNACK refusal, not just the deadline, reaches the caller:
			// 0x86 on v5; mochi answers v3.1.1 with 0x05 Not authorized.
			want := map[ProtocolVersion]string{V5: "Bad User Name or Password", V311: "not Authorized"}[version]
			for name, auth := range map[string]AuthenticatorInterface{"wrong password": Credentials{Username: "ha", Password: "wrong"}, "anonymous": nil} {
				err := connectErr(t, broker, version, auth)
				assert.ErrorIs(t, err, context.DeadlineExceeded, name)
				assert.ErrorContains(t, err, want, name)
			}
		})
	}
}

func TestBadPasswordIsAnMQTTErrorOnV5(t *testing.T) {
	broker := mqtttest.New(t)
	broker.RequireCredentials("ha", "s3cret")
	var mqttErr MQTTError
	require.ErrorAs(t, connectErr(t, broker, V5, Credentials{Username: "ha", Password: "wrong"}), &mqttErr)
	assert.Equal(t, ReasonCode(0x86), ReasonCode(mqttErr))
}

// Password and client certificate together, as a broker that checks both
// asks for.
func TestCredentialsOverMutualTLS(t *testing.T) {
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			p := generatePKI(t)
			broker := mqtttest.NewTLS(t, p.ServerTLS(true))
			broker.RequireCredentials("ha", "s3cret")

			require.NoError(t, connectErr(t, broker, version, Credentials{Username: "ha", Password: "s3cret"}, WithTLSConfig(clientTLS(t, p, &p.Client))))
			assert.Equal(t, "ha", broker.Username(t, "probe"))
			assert.NotNil(t, broker.PeerCertificate(t, "probe"))
		})
	}
}

// A TLS configuration with a clear-text URL is a mistake that would
// otherwise connect without TLS and without saying so.
func TestTLSConfigWithAClearTextSchemeIsRefused(t *testing.T) {
	c := NewClient(WithBroker("tcp://localhost:1"), WithTLSConfig(&tls.Config{}))
	err := c.Connect(context.Background(), nil)
	require.ErrorContains(t, err, "does not use TLS")
}

func TestCredentialsDoNotPrintThePassword(t *testing.T) {
	creds := Credentials{Username: "ha", Password: "s3cret"}
	var logged bytes.Buffer
	slog.New(slog.NewTextHandler(&logged, nil)).Info("connecting", "auth", creds)

	for _, printed := range []string{fmt.Sprint(creds), fmt.Sprintf("%v %+v %#v %s", creds, creds, creds, creds), logged.String()} {
		assert.NotContains(t, printed, "s3cret")
		assert.Contains(t, printed, "ha")
	}
}

func TestLoadTLSConfigErrors(t *testing.T) {
	p := generatePKI(t)
	dir := t.TempDir()
	require.NoError(t, p.WriteFiles(dir))

	_, err := LoadTLSConfig("", filepath.Join(dir, "client.crt"), "")
	assert.ErrorContains(t, err, "both certFile and keyFile")
	_, err = LoadTLSConfig(filepath.Join(dir, "missing.crt"), "", "")
	assert.Error(t, err)
	_, err = LoadTLSConfig(filepath.Join(dir, "client.key"), "", "")
	assert.ErrorContains(t, err, "no PEM certificate")
	_, err = LoadTLSConfig("", filepath.Join(dir, "client.crt"), filepath.Join(dir, "untrusted.key"))
	assert.ErrorContains(t, err, "client certificate")
}

func TestWithTLSConfigIsClonedWithATLS12Floor(t *testing.T) {
	mine := &tls.Config{ServerName: "broker"}
	u, err := url.Parse("mqtts://broker:8883")
	require.NoError(t, err)
	got, err := connectionTLS(mine, u)
	require.NoError(t, err)
	assert.Equal(t, uint16(tls.VersionTLS12), got.MinVersion)
	assert.Equal(t, "broker", got.ServerName)
	assert.Zero(t, mine.MinVersion, "the caller's configuration is not modified")
}
