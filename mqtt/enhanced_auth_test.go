package mqtt

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"testing"

	"github.com/eclipse/paho.golang/paho"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xdg-go/scram"
)

// RFC 7677 §3, "a simple example of a SCRAM-SHA-256 authentication exchange
// when the client doesn't support channel bindings. The username 'user' and
// password 'pencil' are being used." Copied from
// https://www.rfc-editor.org/rfc/rfc7677.txt, each message joined onto one line.
const (
	rfc7677ClientNonce = "rOprNGfwEbeRWgbNEkqO"
	rfc7677ClientFirst = "n,,n=user,r=rOprNGfwEbeRWgbNEkqO"
	rfc7677ServerFirst = "r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096"
	rfc7677ClientFinal = "c=biws,r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0,p=dHzbZapWIk4jUhN+Ute9ytag9zjfMHgsqmmiz7AndVQ="
	rfc7677ServerFinal = "v=6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl95G4="
)

func rfc7677Authenticator() *scramAuthenticator {
	return newSCRAM("SCRAM-SHA-256", scram.SHA256, "user", "pencil", func() string { return rfc7677ClientNonce })
}

func TestSCRAMSHA256ProducesTheRFC7677Exchange(t *testing.T) {
	a := rfc7677Authenticator()
	require.Equal(t, "SCRAM-SHA-256", a.Method())

	exchange, first, err := a.Start(context.Background())
	require.NoError(t, err)
	assert.Equal(t, rfc7677ClientFirst, string(first))

	final, err := exchange.Continue([]byte(rfc7677ServerFirst))
	require.NoError(t, err)
	assert.Equal(t, rfc7677ClientFinal, string(final))

	assert.NoError(t, exchange.Finish([]byte(rfc7677ServerFinal)))
}

// The last message is the broker's proof that it knows the password. A broker
// that sends none, or a wrong one, has not proven anything.
func TestSCRAMRefusesABrokerThatDoesNotProveItself(t *testing.T) {
	for name, final := range map[string][]byte{
		"none":  nil,
		"wrong": []byte("v=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="),
		"error": []byte("e=other-error"),
	} {
		t.Run(name, func(t *testing.T) {
			exchange, _, err := rfc7677Authenticator().Start(context.Background())
			require.NoError(t, err)
			_, err = exchange.Continue([]byte(rfc7677ServerFirst))
			require.NoError(t, err)
			assert.Error(t, exchange.Finish(final))
		})
	}
}

func TestSCRAMMethodNames(t *testing.T) {
	assert.Equal(t, "SCRAM-SHA-256", SCRAMSHA256("u", "p").Method())
	assert.Equal(t, "SCRAM-SHA-512", SCRAMSHA512("u", "p").Method())
}

func TestSCRAMDoesNotPrintTheCredentials(t *testing.T) {
	printed := fmt.Sprint(SCRAMSHA256("alice", "s3cret"))
	assert.NotContains(t, printed, "s3cret")
	assert.NotContains(t, printed, "alice")
}

func TestEnhancedAuthNeedsV5(t *testing.T) {
	c := NewClient(WithBroker("tcp://localhost:1"), WithProtocolVersion(V311), WithEnhancedAuth(SCRAMSHA256("u", "p")))
	assert.ErrorIs(t, c.Connect(context.Background(), nil), errEnhancedAuthNeedsV5)
}

// The CONNECT names the method and carries the first message, beside the
// will and the user name and password, which stay.
func TestEnhancedAuthFillsTheConnectPacket(t *testing.T) {
	m := pahoV5ConnFor(t, WithWill(Will{Topic: "w", Payload: []byte("offline")}))
	m.authenticator = Credentials{Username: "ha", Password: "p"}
	m.setEnhancedAuth(rfc7677Authenticator())

	connect, err := m.buildPahoConnectPacket(autopahoConnect(), &url.URL{})
	require.NoError(t, err)
	require.NotNil(t, connect.Properties)
	assert.Equal(t, "SCRAM-SHA-256", connect.Properties.AuthMethod)
	assert.Equal(t, rfc7677ClientFirst, string(connect.Properties.AuthData))
	assert.Equal(t, "ha", connect.Username)
	assert.NotNil(t, connect.WillMessage)
	require.NotNil(t, connect.Properties.SessionExpiryInterval, "autopaho's session expiry is kept")
	assert.Equal(t, uint32(60), *connect.Properties.SessionExpiryInterval)

	reply := m.enhanced.Authenticate(&paho.Auth{ReasonCode: 0x18, Properties: &paho.AuthProperties{AuthMethod: "SCRAM-SHA-256", AuthData: []byte(rfc7677ServerFirst)}})
	assert.Equal(t, byte(0x18), reply.ReasonCode)
	assert.Equal(t, "SCRAM-SHA-256", reply.Properties.AuthMethod)
	assert.Equal(t, rfc7677ClientFinal, string(reply.Properties.AuthData))

	assert.NoError(t, m.enhanced.finish(&paho.Connack{Properties: &paho.ConnackProperties{AuthData: []byte(rfc7677ServerFinal)}}))
}

// paho writes whatever Authenticate returns, so a challenge that does not
// parse is answered with no data, and Connect's error names the cause.
func TestEnhancedAuthKeepsAFailedChallengeForConnect(t *testing.T) {
	m := pahoV5ConnFor(t)
	m.setEnhancedAuth(rfc7677Authenticator())
	_, err := m.buildPahoConnectPacket(&paho.Connect{}, &url.URL{})
	require.NoError(t, err)

	reply := m.enhanced.Authenticate(&paho.Auth{ReasonCode: 0x18, Properties: &paho.AuthProperties{AuthData: []byte("not scram")}})
	assert.Empty(t, reply.Properties.AuthData)
	assert.ErrorContains(t, m.attempts.explain(context.DeadlineExceeded), "SCRAM-SHA-256")
}

// A broker failing the proof on a reconnect has nobody waiting in Connect,
// so the failure goes to the client's health; on the first connection
// Connect returns it and health stays clear.
func TestUnprovenBrokerOnReconnectIsReported(t *testing.T) {
	for name, reconnect := range map[string]bool{"first connection": false, "reconnect": true} {
		t.Run(name, func(t *testing.T) {
			m := pahoV5ConnFor(t)
			var reported []error
			m.diag.unhealthy = func(err error) { reported = append(reported, err) }
			upCalls := 0
			m.connectionUp = func() { upCalls++ }
			m.topics = func() []string { return nil }
			m.setEnhancedAuth(rfc7677Authenticator())
			if reconnect {
				m.firstUpOnce.Do(func() { close(m.firstUp) })
			}
			_, err := m.buildPahoConnectPacket(&paho.Connect{}, &url.URL{})
			require.NoError(t, err)
			m.enhanced.Authenticate(&paho.Auth{ReasonCode: 0x18, Properties: &paho.AuthProperties{AuthData: []byte(rfc7677ServerFirst)}})

			m.handlePahoConnectionUp(nil, &paho.Connack{Properties: &paho.ConnackProperties{AuthData: []byte("v=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")}})

			assert.Zero(t, upCalls, "an unproven broker is not announced as up")
			require.NotNil(t, m.brokerUnproven.Load())
			if reconnect {
				require.Len(t, reported, 1)
				assert.ErrorContains(t, reported[0], "does not verify")
			} else {
				assert.Empty(t, reported)
			}
		})
	}
}

type failingStart struct{}

func (failingStart) Method() string { return "X" }
func (failingStart) Start(context.Context) (EnhancedAuthExchange, []byte, error) {
	return nil, nil, errors.New("no ticket")
}

func TestEnhancedAuthStartFailureFailsTheAttempt(t *testing.T) {
	m := pahoV5ConnFor(t)
	m.setEnhancedAuth(failingStart{})
	_, err := m.buildPahoConnectPacket(&paho.Connect{}, &url.URL{})
	assert.ErrorContains(t, err, "no ticket")
}
