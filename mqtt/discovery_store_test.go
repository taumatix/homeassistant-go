package mqtt

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscoveryTopic(t *testing.T) {
	for _, test := range []struct {
		topic     string
		component string
		path      string
		ok        bool
	}{
		{topic: "homeassistant/climate/living_room/config", component: "climate", path: "living_room", ok: true},
		{topic: "homeassistant/climate/node/living_room/config", component: "climate", path: "node/living_room", ok: true},
		{topic: "homeassistant/device/hub/config", component: "device", path: "hub", ok: true},
		{topic: "homeassistant/climate/a/b/c/config"},
		{topic: "homeassistant/climate/living_room/state"},
		{topic: "homeassistant/climate//config"},
		{topic: "homeassistant/climate/config"},
		// Core's TOPIC_MATCHER ignores ids with other characters.
		{topic: "homeassistant/climate/living room/config"},
		{topic: "homeassistant/climate/no.de/x/config"},
		{topic: "other/climate/living_room/config"},
	} {
		t.Run(test.topic, func(t *testing.T) {
			component, path, ok := parseDiscoveryTopic("homeassistant", test.topic)
			assert.Equal(t, test.ok, ok)
			assert.Equal(t, test.component, component)
			assert.Equal(t, test.path, path)
		})
	}
}

// announce feeds the store the retained messages of discovery topics under
// "homeassistant/".
func announce(t *testing.T, s *discoveryStore, topic, payload string) {
	t.Helper()
	require.NoError(t, s.handle("homeassistant", Message{Topic: "homeassistant/" + topic, Payload: []byte(payload)}))
}

const device = `{"dev":{"ids":"hub"},"o":{"name":"app"},"cmps":{"lamp":{"p":"light","uniq_id":"lamp_1","cmd_t":"hub/new/set"}}}`

func TestDiscoveryStoreMaintainsConfigs(t *testing.T) {
	s := &discoveryStore{}

	announce(t, s, "climate/living_room/config", `{"name":"Living Room","uniq_id":"living_room_hvac","~":"hvac","mode_stat_t":"~/mode"}`)
	require.NotNil(t, s.lookup("climate", "living_room"))
	assert.Equal(t, "hvac/mode", s.lookup("climate", "living_room")["mode_state_topic"])
	// lookup falls back to the unique id, within the component
	assert.NotNil(t, s.lookup("climate", "living_room_hvac"))
	assert.Nil(t, s.lookup("light", "living_room"))

	before := s.currentVersion()
	for _, ignored := range []string{`{`, `[]`, `{"o":{}}`} {
		announce(t, s, "climate/broken/config", ignored)
	}
	assert.Equal(t, []string{"living_room"}, s.ids("climate"))
	assert.Greater(t, s.currentVersion(), before, "the burst of retained messages is still flowing")

	announce(t, s, "climate/living_room/config", "")
	assert.Empty(t, s.ids("climate"))
}

func TestDiscoveryStoreDeviceComponents(t *testing.T) {
	s := &discoveryStore{}

	announce(t, s, "device/hub/config", `{"dev":{"ids":"hub"},"o":{"name":"app"},"cmps":{
	  "lamp":{"p":"light","uniq_id":"lamp_1"},"fan":{"p":"fan","uniq_id":"fan_1"},"other":{"p":"light","uniq_id":"other_1"}}}`)
	assert.Equal(t, []string{"hub/lamp", "hub/other"}, s.ids("light"))
	assert.Equal(t, []string{"hub/fan"}, s.ids("fan"))
	assert.NotNil(t, s.lookup("light", "lamp_1"))

	// Only its platform removes a component; leaving it out does not.
	announce(t, s, "device/hub/config", `{"dev":{"ids":"hub"},"o":{"name":"app"},"cmps":{"other":{"p":"light"}}}`)
	assert.Equal(t, []string{"hub/lamp"}, s.ids("light"))
	assert.Equal(t, []string{"hub/fan"}, s.ids("fan"))

	// An empty payload removes all that this topic announced.
	announce(t, s, "light/elsewhere/config", `{"name":"x"}`)
	announce(t, s, "device/hub/config", "")
	assert.Equal(t, []string{"elsewhere"}, s.ids("light"))
	assert.Empty(t, s.ids("fan"))
}

func TestDiscoveryStoreDeviceTopicWithNodeID(t *testing.T) {
	s := &discoveryStore{}
	announce(t, s, "device/node/hub/config", device)
	// Home Assistant's discovery id is "hub node lamp".
	assert.Equal(t, []string{"hub/node/lamp"}, s.ids("light"))
}

// An entity belongs to the topic that announced it (core's entity.py,
// _async_discovery_callback): "<node>/<object>" is the same entity as the
// device component of that name.
func TestDiscoveryStoreOwnership(t *testing.T) {
	s := &discoveryStore{}
	announce(t, s, "light/hub/lamp/config", `{"uniq_id":"lamp_1","cmd_t":"hub/old/set"}`)
	command := func() any { return s.lookup("light", "hub/lamp")["command_topic"] }

	announce(t, s, "device/hub/config", device)
	assert.Equal(t, "hub/old/set", command(), "another topic cannot take it over")
	announce(t, s, "device/hub/config", "")
	assert.Equal(t, "hub/old/set", command(), "nor remove it")

	// A migration request from a topic that owns nothing does nothing.
	announce(t, s, "device/hub/config", `{"migrate_discovery":true}`)
	assert.Equal(t, "hub/old/set", command())
}

// The documented migration: release on the old topic, announce on the new one,
// clear the old one. The two topics arrive on different subscriptions, whose
// deliveries are not ordered with each other, so either may be handled first.
func TestDiscoveryStoreMigration(t *testing.T) {
	release := func(s *discoveryStore) {
		announce(t, s, "light/hub/lamp/config", `{"migr_discvry":true}`)
	}
	takeOver := func(s *discoveryStore) { announce(t, s, "device/hub/config", device) }

	for name, steps := range map[string][]func(*discoveryStore){
		"in order":                      {release, takeOver},
		"the new topic delivered first": {takeOver, release},
	} {
		t.Run(name, func(t *testing.T) {
			s := &discoveryStore{}
			announce(t, s, "light/hub/lamp/config", `{"uniq_id":"lamp_1","cmd_t":"hub/old/set"}`)
			for _, step := range steps {
				step(s)
			}
			require.NotNil(t, s.lookup("light", "hub/lamp"))
			assert.Equal(t, "hub/new/set", s.lookup("light", "hub/lamp")["command_topic"])

			announce(t, s, "light/hub/lamp/config", "")
			assert.NotNil(t, s.lookup("light", "hub/lamp"), "clearing the old topic leaves it")
		})
	}
}

// A waiting announcement that its own topic withdraws is not promoted later.
func TestDiscoveryStoreForgetsWithdrawnAnnouncements(t *testing.T) {
	for name, withdraw := range map[string]string{"removed": "", "released": `{"migrate_discovery":true}`} {
		t.Run(name, func(t *testing.T) {
			s := &discoveryStore{}
			announce(t, s, "light/hub/lamp/config", `{"cmd_t":"hub/old/set"}`)
			announce(t, s, "device/hub/config", device)
			announce(t, s, "device/hub/config", withdraw)
			announce(t, s, "light/hub/lamp/config", `{"migrate_discovery":true}`)
			assert.Empty(t, s.ids("light"))
		})
	}
}
