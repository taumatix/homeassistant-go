package mqtt

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/paho"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pahoV5ConnFor builds a pahoV5Conn the way streamingManager.connect does,
// without opening a connection. buildPahoConnectPacket lives on this type --
// it is v5-only, since 3.1.1's connect packet is built by paho.mqtt.golang
// itself from ClientOptions (see conn_v311_test.go).
func pahoV5ConnFor(t *testing.T, options ...Option) *pahoV5Conn {
	t.Helper()
	c := NewClient(options...)
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	conn := newPahoV5Conn(c.brokerURL, "test", c.will, nil, nil, nil, nil)
	conn.ctx = ctx
	return conn
}

func TestWithWillPopulatesTheConnectPacket(t *testing.T) {
	// Without a Last Will, a device keeps whatever availability it last
	// published. Close reports offline on an orderly shutdown, but SIGKILL, an
	// OOM kill or a lost node never reach that code, so Home Assistant goes on
	// showing every entity as available.
	m := pahoV5ConnFor(t, WithWill(Will{
		Topic:   "homeassistant-go/demo/availability",
		Payload: []byte("offline"),
		QoS:     1,
		Retain:  true,
	}))

	connect, err := m.buildPahoConnectPacket(&paho.Connect{}, &url.URL{})
	require.NoError(t, err)
	require.NotNil(t, connect.WillMessage, "no will was set on the connect packet")

	assert.Equal(t, "homeassistant-go/demo/availability", connect.WillMessage.Topic)
	assert.Equal(t, "offline", string(connect.WillMessage.Payload))
	assert.Equal(t, byte(1), connect.WillMessage.QoS)
	assert.True(t, connect.WillMessage.Retain,
		"an availability will must be retained so Home Assistant reads it on its next start")
}

func TestNoWillByDefault(t *testing.T) {
	m := pahoV5ConnFor(t)

	connect, err := m.buildPahoConnectPacket(&paho.Connect{}, &url.URL{})
	require.NoError(t, err)

	assert.Nil(t, connect.WillMessage, "clients that did not ask for a will must not get one")
}

func TestWillIsSetOnAnonymousConnections(t *testing.T) {
	// buildPahoConnectPacket returns early when there is no authenticator, so
	// a will set after that check would be silently dropped for every broker
	// without authentication -- which is the common case for a home broker.
	m := pahoV5ConnFor(t, WithWill(Will{Topic: "homeassistant-go/demo/availability", Payload: []byte("offline")}))
	require.Nil(t, m.authenticator, "this test is meaningless with an authenticator")

	connect, err := m.buildPahoConnectPacket(&paho.Connect{}, &url.URL{})
	require.NoError(t, err)

	assert.NotNil(t, connect.WillMessage,
		"an anonymous connection needs its will just as much as an authenticated one")
}

// staticAuthenticator supplies fixed credentials.
type staticAuthenticator struct{}

func (staticAuthenticator) GetAuthentication(context.Context) (*AuthenticationData, error) {
	return &AuthenticationData{
		Username:  "user",
		Password:  "secret",
		ExpiresAt: time.Now().Add(time.Hour),
	}, nil
}

func TestWillCoexistsWithAuthentication(t *testing.T) {
	m := pahoV5ConnFor(t, WithWill(Will{Topic: "homeassistant-go/demo/availability", Payload: []byte("offline")}))
	m.authenticator = staticAuthenticator{}

	connect, err := m.buildPahoConnectPacket(&paho.Connect{}, &url.URL{})
	require.NoError(t, err)

	require.NotNil(t, connect.WillMessage)
	assert.Equal(t, "homeassistant-go/demo/availability", connect.WillMessage.Topic)
	assert.Equal(t, "user", connect.Username, "credentials must survive alongside the will")
	assert.True(t, connect.UsernameFlag)
}
