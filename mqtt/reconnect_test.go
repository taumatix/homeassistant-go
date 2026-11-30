package mqtt

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// awaitConnectionUp waits for one notification, failing rather than hanging so
// a callback that never fires reads as a broken seam instead of a timeout.
func awaitConnectionUp(t *testing.T, ups <-chan struct{}, why string) {
	t.Helper()
	select {
	case <-ups:
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for the connection-up callback after %s", why)
	}
}

// drainConnectionUps empties the channel without blocking.
func drainConnectionUps(ups <-chan struct{}) {
	for {
		select {
		case <-ups:
		default:
			return
		}
	}
}

func TestOnConnectionUpFiresOnTheFirstConnectAndOnEveryReconnect(t *testing.T) {
	// A consumer publishing retained discovery configs has no other way to
	// learn that it must republish them: a broker restarted without
	// persistence has forgotten every retained message it held, and the
	// reconnect that follows is the only observable trace of it.
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			ups := make(chan struct{}, 8)
			clientID := "ha-connection-up-" + protocolName(version)

			connectClient(t, broker, version, clientID, WithOnConnectionUp(func() {
				ups <- struct{}{}
			}))

			awaitConnectionUp(t, ups, "the first connection")

			// Drained before the kill, so the notification awaited below can
			// only have come from the reconnect. Without this the test passes
			// on a duplicate from the initial connect and proves nothing --
			// and it would look identical, since autopaho's first retry has a
			// zero backoff and reconnects within milliseconds.
			drainConnectionUps(ups)
			require.Empty(t, ups)

			broker.KillConnection(t, clientID)

			awaitConnectionUp(t, ups, "the reconnect")
		})
	}
}

func TestOnConnectionUpFiresWithNoSubscriptionsRegistered(t *testing.T) {
	// The resubscribe loop returns early when nothing is registered. A
	// notification folded into that loop would then never reach a client that
	// only publishes -- which is exactly the client that needs it, since
	// publishing is how retained state is restored.
	broker := mqtttest.New(t)
	ups := make(chan struct{}, 2)

	c := connectClient(t, broker, V5, "ha-connection-up-no-subs", WithOnConnectionUp(func() {
		ups <- struct{}{}
	}))
	assert.Empty(t, c.snapshotSubscriptions(), "this test is meaningless with subscriptions")

	awaitConnectionUp(t, ups, "the first connection")
}

func TestConnectWithoutACallbackDoesNotPanic(t *testing.T) {
	broker := mqtttest.New(t)

	connectClient(t, broker, V5, "ha-connection-up-absent")
}
