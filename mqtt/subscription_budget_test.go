package mqtt

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// config builds a discovery payload the way a publisher would.
func config(t *testing.T, qos int, fields map[string]any) []byte {
	t.Helper()
	payload := map[string]any{"qos": qos}
	for k, v := range fields {
		payload[k] = v
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	return body
}

func newTestBudget(warn func(SubscriptionBudgetReport)) *subscriptionBudget {
	return newSubscriptionBudget(WatchSubscriptionBudgetOptions{Warn: warn})
}

func TestQoS0ReservesNothing(t *testing.T) {
	// The whole point of announcing at qos 0: no JetStream consumer, no slot.
	b := newTestBudget(nil)
	for i := 0; i < 200; i++ {
		b.observe(fmt.Sprintf("homeassistant/sensor/car/e%d/config", i),
			config(t, 0, map[string]any{"state_topic": fmt.Sprintf("example/sensors/e%d", i)}))
	}
	reserved, _ := b.totalLocked()
	assert.Equal(t, 0, reserved, "qos 0 subscriptions must not count against the budget")
}

func TestDistinctTopicsAreCountedOnce(t *testing.T) {
	// Home Assistant subscribes once per topic however many entities name it,
	// so one availability topic shared by 50 entities costs one slot, not 50.
	b := newTestBudget(nil)
	for i := 0; i < 50; i++ {
		b.observe(fmt.Sprintf("homeassistant/sensor/car/e%d/config", i),
			config(t, 1, map[string]any{
				"state_topic":        fmt.Sprintf("example/sensors/e%d", i),
				"availability_topic": "example-app/status",
			}))
	}
	reserved, topics := b.totalLocked()
	assert.Equal(t, 51, reserved, "50 state topics plus one shared availability topic")
	assert.Len(t, topics, 51)
}

func TestTrailingWildcardCostsTwo(t *testing.T) {
	// Which is why NATS documents 31 subscriptions when they all end in '#'.
	b := newTestBudget(nil)
	b.observe("homeassistant/sensor/car/e0/config",
		config(t, 1, map[string]any{"state_topic": "example/sensors/#"}))
	reserved, _ := b.totalLocked()
	assert.Equal(t, wildcardCost, reserved)
}

func TestRemovingAnEntityReleasesItsSlots(t *testing.T) {
	// An empty retained payload is how discovery deletes an entity.
	b := newTestBudget(nil)
	b.observe("homeassistant/sensor/car/e0/config",
		config(t, 1, map[string]any{"state_topic": "example/sensors/e0"}))
	reserved, _ := b.totalLocked()
	require.Equal(t, 1, reserved)

	b.observe("homeassistant/sensor/car/e0/config", nil)
	reserved, _ = b.totalLocked()
	assert.Equal(t, 0, reserved, "a deleted entity must give its slot back")
}

func TestReannouncingDoesNotDoubleCount(t *testing.T) {
	// Publishers re-announce on a tick and on every reconnect. Counting each
	// republish would cross the threshold on a healthy system within minutes.
	b := newTestBudget(nil)
	for i := 0; i < 10; i++ {
		b.observe("homeassistant/sensor/car/e0/config",
			config(t, 1, map[string]any{"state_topic": "example/sensors/e0"}))
	}
	reserved, _ := b.totalLocked()
	assert.Equal(t, 1, reserved)
}

func TestCommandTopicsDoNotCount(t *testing.T) {
	// Home Assistant PUBLISHES on a command topic, and publishing reserves
	// nothing -- which is why a button may keep qos 1 for free.
	b := newTestBudget(nil)
	b.observe("homeassistant/button/car/refresh/config",
		config(t, 1, map[string]any{"command_topic": "example/sensors/vin/_refresh/set"}))
	reserved, _ := b.totalLocked()
	assert.Equal(t, 0, reserved)
}

func TestPlatformSpecificStateTopicsCount(t *testing.T) {
	// climate and friends name several subscribe-side topics, all suffixed
	// "state_topic". Each is a separate subscription.
	b := newTestBudget(nil)
	b.observe("homeassistant/climate/house/salon/config",
		config(t, 1, map[string]any{
			"mode_state_topic":        "homeassistant-go/climate/salon/mode",
			"temperature_state_topic": "homeassistant-go/climate/salon/temperature",
			"json_attributes_topic":   "homeassistant-go/climate/salon/attributes",
			"command_topic":           "homeassistant-go/climate/salon/set",
		}))
	reserved, _ := b.totalLocked()
	assert.Equal(t, 3, reserved)
}

func TestWarnsOnceThenOnlyOnGrowth(t *testing.T) {
	// A steady state must be silent: this runs on every discovery message, and
	// a publisher re-announcing 156 entities every five minutes would otherwise
	// emit 156 warnings a tick, forever.
	var reports []SubscriptionBudgetReport
	b := newSubscriptionBudget(WatchSubscriptionBudgetOptions{
		WarnThreshold: 3, Limit: 5,
		Warn: func(r SubscriptionBudgetReport) { reports = append(reports, r) },
	})

	announce := func(i int) {
		b.observe(fmt.Sprintf("homeassistant/sensor/car/e%d/config", i),
			config(t, 1, map[string]any{"state_topic": fmt.Sprintf("example/sensors/e%d", i)}))
	}
	for i := 0; i < 3; i++ {
		announce(i)
	}
	require.Len(t, reports, 1, "the threshold crossing warns exactly once")
	assert.Equal(t, 3, reports[0].Reserved)
	assert.False(t, reports[0].Exceeded())

	// Re-announcing the same entities must say nothing.
	for i := 0; i < 3; i++ {
		announce(i)
	}
	assert.Len(t, reports, 1, "a steady state must stay silent")

	// Growth past the limit speaks again, and says so.
	for i := 3; i < 6; i++ {
		announce(i)
	}
	require.Len(t, reports, 4)
	last := reports[len(reports)-1]
	assert.Equal(t, 6, last.Reserved)
	assert.True(t, last.Exceeded())
	assert.Contains(t, last.String(), "docs.nats.io")
	assert.Contains(t, last.String(), "qos 0")
}

func TestNonConfigAndJunkPayloadsAreIgnored(t *testing.T) {
	b := newTestBudget(nil)
	// A state message on the discovery prefix is not a config.
	b.observe("homeassistant/sensor/car/e0/state", config(t, 1, map[string]any{"state_topic": "x"}))
	// A config topic carrying something that is not JSON at all.
	b.observe("homeassistant/sensor/car/e1/config", []byte("not json"))
	reserved, _ := b.totalLocked()
	assert.Equal(t, 0, reserved)
}

func TestTheDocumentedNATSCapacity(t *testing.T) {
	// Pins the numbers this whole file exists for, against
	// https://docs.nats.io/learn/mqtt/qos-sessions-and-retained -- "at the
	// default of 1024, a session has room for 63 plain subscriptions, or 31 if
	// they all end in '#'".
	assert.Equal(t, 63, SubscriptionLimit, "65535 total / 1024 per subscription")
	assert.Equal(t, 31, SubscriptionLimit/wildcardCost,
		"a trailing '#' costs two, so 63 plain becomes 31 wildcard subscriptions")
	assert.Less(t, SubscriptionWarnThreshold, SubscriptionLimit,
		"warning at or past the limit is too late to act on")
}
