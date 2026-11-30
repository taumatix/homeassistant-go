package mqtt_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/lock"
	"github.com/taumatix/homeassistant-go/domains/vacuum"
	"github.com/taumatix/homeassistant-go/mqtt"
)

// journal records when callbacks start and end.
type journal struct {
	mu      sync.Mutex
	entries []string
}

func (j *journal) add(entry string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = append(j.entries, entry)
}

func (j *journal) read() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.entries)
}

// command is a callback taking a while, as moving a bolt does.
func (j *journal) command(name string, takes time.Duration) func(context.Context) error {
	return func(context.Context) error {
		j.add(name + " starts")
		time.Sleep(takes)
		j.add(name + " ends")
		return nil
	}
}

func awaitEntries(t *testing.T, j *journal, want ...string) {
	t.Helper()
	require.Eventually(t, func() bool { return len(j.read()) >= len(want) }, 10*time.Second, 10*time.Millisecond)
	assert.Equal(t, want, j.read())
}

// The actions of a lock share one command topic: unlocking must not overtake a
// lock still being carried out, or the door ends up locked after UNLOCK.
func TestActionsOnOneCommandTopicRunInOrderAndOneAtATime(t *testing.T) {
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			broker, client := served(t, mqtt.WithTopicRoot("root"), mqtt.WithProtocolVersion(version))
			device, err := lock.NewDevice(t.Context(), client, "door")
			require.NoError(t, err)
			calls := &journal{}
			device.OnLockCommand(calls.command("lock", 300*time.Millisecond))
			device.OnUnlockCommand(calls.command("unlock", 0))

			broker.Publish(t, device.Config().CommandTopic, "LOCK", false)
			broker.Publish(t, device.Config().CommandTopic, "UNLOCK", false)

			awaitEntries(t, calls, "lock starts", "lock ends", "unlock starts", "unlock ends")
		})
	}
}

func TestVacuumActionsRunInOrderAndOneAtATime(t *testing.T) {
	broker, client := served(t, mqtt.WithTopicRoot("root"))
	device, err := vacuum.NewDevice(t.Context(), client, "hoover")
	require.NoError(t, err)
	calls := &journal{}
	device.OnStartCommand(calls.command("start", 300*time.Millisecond))
	device.OnStopCommand(calls.command("stop", 0))
	device.OnReturnToBaseCommand(calls.command("return", 0))
	topic := *device.Config().CommandTopic

	broker.Publish(t, topic, "start", false)
	broker.Publish(t, topic, "stop", false)
	broker.Publish(t, topic, "return_to_base", false)

	awaitEntries(t, calls, "start starts", "start ends", "stop starts", "stop ends", "return starts", "return ends")
}
