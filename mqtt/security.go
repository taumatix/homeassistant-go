package mqtt

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
)

// Credentials authenticates with a fixed user name and password, on MQTT 5.0
// and 3.1.1 alike. Pass it to Connect:
//
//	err := client.Connect(ctx, mqtt.Credentials{Username: "ha", Password: secret})
//
// For credentials that change or expire, implement AuthenticatorInterface: it
// is asked again on every reconnect.
type Credentials struct {
	Username string
	Password string
}

// GetAuthentication returns the user name and password, with no expiry.
func (c Credentials) GetAuthentication(context.Context) (*AuthenticationData, error) {
	return &AuthenticationData{Username: c.Username, Password: c.Password}, nil
}

// String names the user and hides the password, so printing Credentials
// with fmt does not print the secret.
func (c Credentials) String() string {
	return fmt.Sprintf("mqtt.Credentials{Username: %q, Password: %s}", c.Username, redacted(c.Password))
}

// GoString is String, for %#v.
func (c Credentials) GoString() string { return c.String() }

// LogValue hides the password from log/slog.
func (c Credentials) LogValue() slog.Value {
	return slog.GroupValue(slog.String("username", c.Username), slog.String("password", redacted(c.Password)))
}

func redacted(secret string) string {
	if secret == "" {
		return `""`
	}
	return "[redacted]"
}

// WithTLSConfig sets the TLS configuration used to reach the broker, on MQTT
// 5.0 and 3.1.1 alike: a private certificate authority in RootCAs, a client
// certificate in Certificates for mutual TLS, a ServerName. LoadTLSConfig
// builds one from files.
//
// TLS is used for the broker URL schemes mqtts, ssl, tls, mqtt+ssl, tcps and
// wss. Connect refuses a TLS configuration with any other scheme rather than
// connect in clear text when TLS was asked for.
//
// The configuration is cloned when Connect runs. A MinVersion of zero is
// raised to TLS 1.2, which is also what a client without this option uses.
func WithTLSConfig(cfg *tls.Config) Option {
	return func(c *Client) {
		c.tlsConfig = cfg
	}
}

// LoadTLSConfig builds a TLS configuration from PEM files, the three that
// Home Assistant's own MQTT integration asks for. caFile names the
// certificate authority that signed the broker's certificate; empty trusts
// the system's. certFile and keyFile are the client certificate and its key
// for mutual TLS; leave both empty when the broker does not ask for one.
func LoadTLSConfig(caFile, certFile, keyFile string) (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("mqtt: certificate authority: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("mqtt: certificate authority: no PEM certificate in %s", caFile)
		}
		cfg.RootCAs = pool
	}
	if (certFile == "") != (keyFile == "") {
		return nil, errors.New("mqtt: a client certificate needs both certFile and keyFile")
	}
	if certFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, fmt.Errorf("mqtt: client certificate: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}

// usesTLS reports whether the Paho clients dial u with TLS. Both clients
// accept the same schemes (paho.golang autopaho/net.go and paho.mqtt.golang
// netconn.go, at the versions in go.mod).
func usesTLS(u *url.URL) bool {
	switch u.Scheme {
	case "mqtts", "ssl", "tls", "mqtt+ssl", "tcps", "wss":
		return true
	}
	return false
}

// tlsOrFloor is what a connection dials TLS schemes with: cfg, or the TLS 1.2
// floor alone when there is none (tests build connections without Connect).
func tlsOrFloor(cfg *tls.Config) *tls.Config {
	if cfg == nil {
		return &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return cfg
}

// connectionTLS is the TLS configuration a connection to u dials with: a
// clone of the configured one with TLS 1.2 as the floor, or that floor alone.
func connectionTLS(cfg *tls.Config, u *url.URL) (*tls.Config, error) {
	if cfg == nil {
		return &tls.Config{MinVersion: tls.VersionTLS12}, nil
	}
	if !usesTLS(u) {
		return nil, fmt.Errorf("mqtt: WithTLSConfig is set but broker URL scheme %q does not use TLS; use mqtts://", u.Scheme)
	}
	cfg = cfg.Clone()
	if cfg.MinVersion == 0 {
		cfg.MinVersion = tls.VersionTLS12
	}
	return cfg, nil
}
