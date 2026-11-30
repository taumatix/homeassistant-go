package mqtt

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// allocatedBy reports the bytes fn allocates, freed or not.
func allocatedBy(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// entries renders count members of a JSON object.
func entries(count int, member func(i int) string) string {
	members := make([]string, count)
	for i := range members {
		members[i] = member(i)
	}
	return strings.Join(members, ",")
}

// baseBomb is about 200 KB which would expand to 500 MB: a long "~" used by
// many options.
func baseBomb(prefix string) string {
	return fmt.Sprintf(`{%s"~": %q, %s}`, prefix, strings.Repeat("a", 100_000),
		entries(5000, func(i int) string { return fmt.Sprintf(`"x%d_topic": "~"`, i) }))
}

func deviceBomb(device string, components int) []byte {
	return fmt.Appendf(nil, `{"device": {"identifiers": ["d"], "name": %q}, "origin": {"name": "o"}, "components": {%s}}`,
		device, entries(components, func(i int) string {
			return fmt.Sprintf(`"c%d": {"platform": "switch", "unique_id": "u%d", "command_topic": "t"}`, i, i)
		}))
}

func assertRefusedCheaply(t *testing.T, expand func() error) {
	t.Helper()
	var err error
	allocated := allocatedBy(func() { err = expand() })

	assert.ErrorIs(t, err, ErrDiscoveryTooLarge)
	assert.Less(t, allocated, uint64(100<<20), "the limit must hold while expanding, not after")
}

func TestATopicBaseCannotBlowUpAConfig(t *testing.T) {
	assertRefusedCheaply(t, func() error {
		_, err := ExpandDiscoveryConfig([]byte(baseBomb("")))
		return err
	})
}

func TestATopicBaseCannotBlowUpAComponent(t *testing.T) {
	component := baseBomb(`"platform": "switch", "unique_id": "u", `)
	payload := `{"device": {"identifiers": ["d"]}, "origin": {"name": "o"}, "components": {"c": ` + component + `}}`

	assertRefusedCheaply(t, func() error {
		_, err := ExpandDeviceDiscovery([]byte(payload))
		return err
	})
}

func TestASharedDeviceBlockCannotBlowUpTheComponents(t *testing.T) {
	// Each of the components gets a copy of the device block.
	assertRefusedCheaply(t, func() error {
		_, err := ExpandDeviceDiscovery(deviceBomb(strings.Repeat("n", 100_000), 900))
		return err
	})
}

func TestTooManyComponentsAreRefused(t *testing.T) {
	_, err := ExpandDeviceDiscovery(deviceBomb("n", MaxDiscoveryComponents+1))

	assert.ErrorIs(t, err, ErrDiscoveryTooLarge)
	assert.ErrorContains(t, err, "components")
}

func TestTooLargeAPayloadIsRefusedUnread(t *testing.T) {
	payload := []byte(`{"name": "` + strings.Repeat("a", MaxDiscoveryPayloadSize) + `"}`)

	assertRefusedCheaply(t, func() error {
		_, err := ExpandDiscoveryConfig(payload)
		return err
	})
	_, err := ExpandDeviceDiscovery(payload)
	assert.ErrorIs(t, err, ErrDiscoveryTooLarge)
}

func TestALargeDevicePayloadWithinTheLimitsIsRead(t *testing.T) {
	components, err := ExpandDeviceDiscovery(deviceBomb(strings.Repeat("n", 200), MaxDiscoveryComponents))

	require.NoError(t, err)
	assert.Len(t, components, MaxDiscoveryComponents)
}

// Home Assistant has no such limits, so a payload past one is not ignored in
// silence: the store reports it, and the subscription logs it.
func TestTheDiscoveryStoreReportsAPayloadPastTheLimits(t *testing.T) {
	store := &discoveryStore{}

	single := store.handle("ha", Message{Topic: "ha/switch/bomb/config", Payload: []byte(baseBomb(""))})
	device := store.handle("ha", Message{Topic: "ha/device/bomb/config", Payload: deviceBomb("n", MaxDiscoveryComponents+1)})

	assert.ErrorIs(t, single, ErrDiscoveryTooLarge)
	assert.ErrorIs(t, device, ErrDiscoveryTooLarge)
	assert.Empty(t, store.ids("switch"))
}
