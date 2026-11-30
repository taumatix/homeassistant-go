package ha

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMQTTDeviceDetailsLinkFieldsUseDocumentedKeys(t *testing.T) {
	device := MQTTDeviceDetails{
		Identifiers:      []string{"bridge-1"},
		Name:             "Bridge",
		ConfigurationURL: "http://bridge.local/",
		Connections:      [][2]string{{"mac", "aa:bb:cc:00:11:22"}},
		SuggestedArea:    "Garage",
		ViaDevice:        "hub-0",
	}

	raw, err := json.Marshal(device)

	require.NoError(t, err)
	assert.JSONEq(t, `{"identifiers":["bridge-1"],"name":"Bridge","configuration_url":"http://bridge.local/",
		"connections":[["mac","aa:bb:cc:00:11:22"]],"suggested_area":"Garage","via_device":"hub-0"}`, string(raw))
}

func TestMQTTDeviceDetailsOmitsUnsetLinkFields(t *testing.T) {
	raw, err := json.Marshal(MQTTDeviceDetails{Identifiers: []string{"a"}, Name: "A"})

	require.NoError(t, err)
	assert.JSONEq(t, `{"identifiers":["a"],"name":"A"}`, string(raw))
}
