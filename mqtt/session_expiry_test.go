package mqtt

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/paho"
	"github.com/stretchr/testify/require"
)

type fixedAuth AuthenticationData

func (a fixedAuth) GetAuthentication(context.Context) (*AuthenticationData, error) {
	d := AuthenticationData(a)
	return &d, nil
}

// autopahoConnect is the CONNECT autopaho hands buildPahoConnectPacket: its
// own SessionExpiryInterval (autopahoConfig sets 60) is already in place.
func autopahoConnect() *paho.Connect {
	interval := uint32(60)
	return &paho.Connect{Properties: &paho.ConnectProperties{SessionExpiryInterval: &interval}}
}

func sessionExpiry(t *testing.T, auth AuthenticatorInterface) uint32 {
	t.Helper()
	m := pahoV5ConnFor(t)
	m.authenticator = auth
	connect, err := m.buildPahoConnectPacket(autopahoConnect(), &url.URL{})
	require.NoError(t, err)
	require.NotNil(t, connect.Properties)
	require.NotNil(t, connect.Properties.SessionExpiryInterval)
	return *connect.Properties.SessionExpiryInterval
}

// Credentials that never expire have a zero ExpiresAt. time.Until of the zero
// time is a large negative duration, and converting a negative float to uint32
// is implementation-defined in Go: arm64 sent 0, amd64 0x80000000 (about 68
// years of session the broker had to keep). They keep the interval an
// anonymous client sends.
func TestCredentialsWithoutExpiryKeepTheDefaultSessionExpiry(t *testing.T) {
	require.Equal(t, uint32(60), sessionExpiry(t, fixedAuth{Username: "u", Password: "p"}))
}

func TestExpiredCredentialsKeepTheDefaultSessionExpiry(t *testing.T) {
	require.Equal(t, uint32(60), sessionExpiry(t, fixedAuth{Username: "u", Password: "p", ExpiresAt: time.Now().Add(-time.Hour)}))
}

// Credentials with an expiry ahead still bound the session to it, as before.
func TestExpiringCredentialsBoundTheSession(t *testing.T) {
	got := sessionExpiry(t, fixedAuth{Username: "u", Password: "p", ExpiresAt: time.Now().Add(time.Hour)})
	require.InDelta(t, 3600, got, 5)
}
