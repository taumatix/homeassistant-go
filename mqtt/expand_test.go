package mqtt_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt"
)

// The payloads of test_discovery_expansion, _2 and _3 in Home Assistant's
// tests/components/mqtt/test_discovery.py (2026.11.3), verbatim.
const (
	coreExpansion = `{ "~": "some/base/topic",
  "name": "DiscoveryExpansionTest1",
  "stat_t": "test_topic/~",
  "cmd_t": "~/test_topic",
  "availability": [
    {
      "topic":"~/avail_item1",
      "payload_available": "available",
      "payload_not_available": "not_available"
    },
    {
      "t":"avail_item2/~",
      "pl_avail": "available",
      "pl_not_avail": "not_available"
    }
  ],
  "dev":{
    "ids":["5706DF"],
    "name":"DiscoveryExpansionTest1 Device",
    "mdl":"Generic",
    "hw":"rev1",
    "sw":"1.2.3.4",
    "mf":"None",
    "sa":"default_area"
  }
}`
	coreExpansionSingleAvailability = `{ "~": "some/base/topic",
  "name": "DiscoveryExpansionTest1",
  "stat_t": "test_topic/~",
  "cmd_t": "~/test_topic",
  "availability": {
    "t":"~/avail_item1",
    "pl_avail": "available",
    "pl_not_avail": "not_available"
  },
  "dev":{
    "ids":["5706DF"],
    "name":"DiscoveryExpansionTest1 Device",
    "mdl":"Generic",
    "hw":"rev1",
    "sw":"1.2.3.4",
    "mf":"None",
    "sa":"default_area"
  }
}`
	coreExpansionBrokenAvailability = `{ "~": "some/base/topic",
  "name": "DiscoveryExpansionTest1",
  "stat_t": "test_topic/~",
  "cmd_t": "~/test_topic",
  "availability": "incorrect",
  "dev":{
    "ids":["5706DF"],
    "name":"DiscoveryExpansionTest1 Device",
    "mdl":"Generic",
    "hw":"rev1",
    "sw":"1.2.3.4",
    "mf":"None",
    "sa":"default_area"
  }
}`
	expandedDevice = `{
  "identifiers":["5706DF"],
  "name":"DiscoveryExpansionTest1 Device",
  "model":"Generic",
  "hw_version":"rev1",
  "sw_version":"1.2.3.4",
  "manufacturer":"None",
  "suggested_area":"default_area"
}`
)

func TestExpandDiscoveryConfig(t *testing.T) {
	for name, test := range map[string]struct{ payload, expanded string }{
		"core test_discovery_expansion": {
			payload: coreExpansion,
			expanded: `{
  "name": "DiscoveryExpansionTest1",
  "state_topic": "test_topic/some/base/topic",
  "command_topic": "some/base/topic/test_topic",
  "availability": [
    {"topic":"some/base/topic/avail_item1","payload_available":"available","payload_not_available":"not_available"},
    {"topic":"avail_item2/some/base/topic","payload_available":"available","payload_not_available":"not_available"}
  ],
  "device": ` + expandedDevice + `}`,
		},
		"core test_discovery_expansion_2, one availability": {
			payload: coreExpansionSingleAvailability,
			expanded: `{
  "name": "DiscoveryExpansionTest1",
  "state_topic": "test_topic/some/base/topic",
  "command_topic": "some/base/topic/test_topic",
  "availability": [
    {"topic":"some/base/topic/avail_item1","payload_available":"available","payload_not_available":"not_available"}
  ],
  "device": ` + expandedDevice + `}`,
		},
		"core test_discovery_expansion_3, broken availability is left for validation": {
			payload: coreExpansionBrokenAvailability,
			expanded: `{
  "name": "DiscoveryExpansionTest1",
  "state_topic": "test_topic/some/base/topic",
  "command_topic": "some/base/topic/test_topic",
  "availability": "incorrect",
  "device": ` + expandedDevice + `}`,
		},
		"an abbreviation overrides the full name": {
			payload:  `{"state_topic":"full","stat_t":"short"}`,
			expanded: `{"state_topic":"short"}`,
		},
		"only topic options take the base": {
			payload:  `{"~":"base","name":"~","stat_t":"a/~/b","payload_on":"~/on","json_attr_t":"~","qos":1}`,
			expanded: `{"name":"~","state_topic":"a/~/b","payload_on":"~/on","json_attributes_topic":"base","qos":1}`,
		},
		"both ends: core applies the trailing rule to the original value": {
			payload:  `{"~":"base","stat_t":"~/x/~"}`,
			expanded: `{"state_topic":"~/x/base"}`,
		},
		"without a base a tilde stays": {
			payload:  `{"stat_t":"~/state"}`,
			expanded: `{"state_topic":"~/state"}`,
		},
		"origin and one device identifier": {
			payload:  `{"o":{"name":"app","sw":"1","url":"https://example.org"},"dev":{"ids":"one","cns":[["mac","aa"]]}}`,
			expanded: `{"origin":{"name":"app","sw_version":"1","support_url":"https://example.org"},"device":{"identifiers":["one"],"connections":[["mac","aa"]]}}`,
		},
		"a child device": {
			payload:  `{"dev":{"ids":["parent"],"cdev":{"ids":["child"]}}}`,
			expanded: `{"device":{"identifiers":["parent"],"child_device":{"identifiers":["child"]}}}`,
		},
		"large numbers keep their digits": {
			payload:  `{"max":9007199254740993}`,
			expanded: `{"max":9007199254740993}`,
		},
		"a migrate_discovery that is not a request is an option like any other": {
			payload:  `{"migrate_discovery":false,"name":"x"}`,
			expanded: `{"migrate_discovery":false,"name":"x"}`,
		},
		"a falsy abbreviated migration marker is dropped": {
			payload:  `{"migr_discvry":false,"name":"x"}`,
			expanded: `{"name":"x"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			expanded, err := mqtt.ExpandDiscoveryConfig([]byte(test.payload))
			require.NoError(t, err)
			assert.JSONEq(t, test.expanded, string(expanded))
			if name == "large numbers keep their digits" {
				assert.Contains(t, string(expanded), "9007199254740993")
			}
		})
	}
}

func TestExpandDiscoveryConfigRejects(t *testing.T) {
	for name, payload := range map[string]string{
		"nothing":                   ``,
		"not JSON":                  `{`,
		"not an object":             `["a"]`,
		"null":                      `null`,
		"data after the object":     `{} {}`,
		"origin without a name":     `{"o":{"sw":"1"}}`,
		"origin with another key":   `{"o":{"name":"a","extra":1}}`,
		"origin that is not object": `{"o":"app"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := mqtt.ExpandDiscoveryConfig([]byte(payload))
			require.Error(t, err)
			assert.NotErrorIs(t, err, mqtt.ErrDiscoveryMigration)
		})
	}
}

func TestExpandDiscoveryReportsMigration(t *testing.T) {
	for _, payload := range []string{`{"migrate_discovery": true}`, `{"migr_discvry": true}`} {
		_, err := mqtt.ExpandDiscoveryConfig([]byte(payload))
		assert.ErrorIs(t, err, mqtt.ErrDiscoveryMigration, payload)
		_, err = mqtt.ExpandDeviceDiscovery([]byte(payload))
		assert.ErrorIs(t, err, mqtt.ErrDiscoveryMigration, payload)
	}
}

// components indexes the expansion of a device payload by component id.
func components(t *testing.T, payload string) map[string]mqtt.DiscoveryComponent {
	t.Helper()
	expanded, err := mqtt.ExpandDeviceDiscovery([]byte(payload))
	require.NoError(t, err)
	byID := map[string]mqtt.DiscoveryComponent{}
	for _, component := range expanded {
		byID[component.ID] = component
	}
	require.Len(t, byID, len(expanded))
	return byID
}

func TestExpandDeviceDiscovery(t *testing.T) {
	byID := components(t, `{
  "dev": {"ids": "hub", "name": "Hub"},
  "o": {"name": "app", "sw": "2"},
  "stat_t": "shared/state",
  "qos": 2,
  "avty": {"t": "shared/available"},
  "cmps": {
    "lamp": {"p": "light", "uniq_id": "lamp_1", "cmd_t": "~/set", "~": "hub/lamp"},
    "temp": {"p": "sensor", "uniq_id": "temp_1", "stat_t": "temp/state", "avty": [{"t": "~/a"}], "~": "hub/temp"},
    "gone": {"p": "switch"}
  },
  "child_devices": [
    {"ids": ["kid"], "name": "Kid", "cmps": {"button": {"p": "button", "uniq_id": "b1", "cmd_t": "kid/press"}}}
  ]
}`)

	require.Len(t, byID, 4)
	assert.Equal(t, "light", byID["lamp"].Platform)
	assert.JSONEq(t, `{
  "unique_id": "lamp_1",
  "command_topic": "hub/lamp/set",
  "state_topic": "shared/state",
  "qos": 2,
  "availability": [{"topic": "shared/available"}],
  "device": {"identifiers": ["hub"], "name": "Hub"},
  "origin": {"name": "app", "sw_version": "2"}
}`, string(byID["lamp"].Config))
	// The component's own options beat the shared ones, and the base reaches
	// its availability list.
	assert.JSONEq(t, `{
  "unique_id": "temp_1",
  "state_topic": "temp/state",
  "qos": 2,
  "availability": [{"topic": "hub/temp/a"}],
  "device": {"identifiers": ["hub"], "name": "Hub"},
  "origin": {"name": "app", "sw_version": "2"}
}`, string(byID["temp"].Config))
	assert.Equal(t, "switch", byID["gone"].Platform)
	assert.Nil(t, byID["gone"].Config, "a component with only a platform is a removal")
	assert.JSONEq(t, `{
  "unique_id": "b1",
  "command_topic": "kid/press",
  "state_topic": "shared/state",
  "qos": 2,
  "availability": [{"topic": "shared/available"}],
  "device": {"identifiers": ["hub"], "name": "Hub", "child_device": {"identifiers": ["kid"], "name": "Kid"}},
  "origin": {"name": "app", "sw_version": "2"}
}`, string(byID["button"].Config))
}

// A component's base applies to its own copy of a shared availability list, not
// to its siblings'. (Core rewrites the shared list in place; this does not
// reproduce that.)
func TestExpandDeviceDiscoveryDoesNotShareRewrittenAvailability(t *testing.T) {
	byID := components(t, `{"dev":{"ids":"hub"},"o":{"name":"a"},"avty":[{"t":"~/up"}],"cmps":{
  "a":{"p":"button","uniq_id":"a","~":"one"},
  "b":{"p":"button","uniq_id":"b","~":"two"}}}`)

	assert.Contains(t, string(byID["a"].Config), `"one/up"`)
	assert.Contains(t, string(byID["b"].Config), `"two/up"`)
}

func TestExpandDeviceDiscoveryOrdersComponents(t *testing.T) {
	expanded, err := mqtt.ExpandDeviceDiscovery([]byte(`{"dev":{"ids":"h"},"o":{"name":"a"},"cmps":{
  "c":{"p":"button","uniq_id":"c"},"a":{"p":"button","uniq_id":"a"},"b":{"p":"tag"}}}`))
	require.NoError(t, err)
	ids := []string{}
	for _, component := range expanded {
		ids = append(ids, component.ID)
	}
	assert.Equal(t, []string{"a", "b", "c"}, ids)
}

// The rules of DEVICE_DISCOVERY_SCHEMA and
// validate_device_discovery_components in mqtt/schemas.py.
func TestExpandDeviceDiscoveryRejects(t *testing.T) {
	const head = `"dev":{"ids":"hub"},"o":{"name":"a"}`
	const ok = `"cmps":{"a":{"p":"button","uniq_id":"a"}}`
	for name, payload := range map[string]string{
		"nothing":                           ``,
		"not an object":                     `[]`,
		"no device":                         `{"o":{"name":"a"},` + ok + `}`,
		"device without identity":           `{"dev":{"name":"x"},"o":{"name":"a"},` + ok + `}`,
		"no origin":                         `{"dev":{"ids":"hub"},` + ok + `}`,
		"origin without a name":             `{"dev":{"ids":"hub"},"o":{},` + ok + `}`,
		"no components at all":              `{` + head + `}`,
		"a root base":                       `{` + head + `,"~":"root",` + ok + `}`,
		"a root option that is not shared":  `{` + head + `,"name":"x",` + ok + `}`,
		"components not an object":          `{` + head + `,"cmps":[]}`,
		"a component not an object":         `{` + head + `,"cmps":{"a":1}}`,
		"a component without a platform":    `{` + head + `,"cmps":{"a":{"uniq_id":"a"}}}`,
		"an unknown platform":               `{` + head + `,"cmps":{"a":{"p":"toaster","uniq_id":"a"}}}`,
		"an entity without unique_id":       `{` + head + `,"cmps":{"a":{"p":"button","name":"x"}}}`,
		"children not a list":               `{` + head + `,"child_devices":{}}`,
		"a child without identifiers":       `{` + head + `,"child_devices":[{"cmps":{}}]}`,
		"a child with no identifier in it":  `{` + head + `,"child_devices":[{"ids":[],"cmps":{}}]}`,
		"a child without components":        `{` + head + `,"child_devices":[{"ids":"k"}]}`,
		"a child with a tag":                `{` + head + `,"child_devices":[{"ids":"k","cmps":{"t":{"p":"tag"}}}]}`,
		"a component id used twice":         `{` + head + `,` + ok + `,"child_devices":[{"ids":"k","cmps":{"a":{"p":"button"}}}]}`,
		"a child identifier used twice":     `{` + head + `,"child_devices":[{"ids":"k","cmps":{}},{"ids":"k","cmps":{}}]}`,
		"a child identified like its owner": `{` + head + `,"child_devices":[{"ids":"hub","cmps":{}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := mqtt.ExpandDeviceDiscovery([]byte(payload))
			require.Error(t, err)
			assert.NotErrorIs(t, err, mqtt.ErrDiscoveryMigration)
		})
	}
}
