package mqtt

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"syscall"

	paho311 "github.com/eclipse/paho.mqtt.golang"
)

// authGate fails a 3.1.1 connection attempt whose authenticator failed.
//
// paho.mqtt.golang asks for credentials through a function that cannot return
// an error, and then dials. Sending no credentials instead would connect
// anonymously to a broker that admits anonymous clients, under no identity at
// all. So the credentials function records the failure here, and the dial of
// the same attempt refuses it, before any MQTT byte is sent. paho reaches the
// network three ways (netconn.go and websocket.go, v1.5.2), each with its own
// veto: its net.Dialer for tcp, mqtt, unix and direct TLS; the websocket proxy
// function for ws and wss; and the TLS handshake for TLS through an all_proxy
// proxy, which dials without the net.Dialer.
type authGate struct {
	err atomic.Pointer[error]
}

func (g *authGate) set(err error) {
	if err == nil {
		g.err.Store(nil)
		return
	}
	g.err.Store(&err)
}

func (g *authGate) check() error {
	if err := g.err.Load(); err != nil {
		return *err
	}
	return nil
}

// install puts the three vetoes on opts. It keeps paho's defaults otherwise:
// the dial timeout is ConnectTimeout, the websocket proxy comes from the
// environment, and the TLS configuration is the one already set.
func (g *authGate) install(opts *paho311.ClientOptions) {
	opts.SetDialer(&net.Dialer{
		Timeout: opts.ConnectTimeout,
		Control: func(string, string, syscall.RawConn) error { return g.check() },
	})
	opts.SetWebsocketOptions(&paho311.WebsocketOptions{
		Proxy: func(req *http.Request) (*url.URL, error) {
			if err := g.check(); err != nil {
				return nil, err
			}
			return http.ProxyFromEnvironment(req)
		},
	})
	cfg := tlsOrFloor(opts.TLSConfig).Clone()
	verify := cfg.VerifyConnection
	cfg.VerifyConnection = func(state tls.ConnectionState) error {
		if err := g.check(); err != nil {
			return err
		}
		if verify != nil {
			return verify(state)
		}
		return nil
	}
	opts.SetTLSConfig(cfg)
}

// authenticatorError is what a refused attempt reports.
func authenticatorError(err error) error {
	return fmt.Errorf("mqtt: authenticator: %w", err)
}
