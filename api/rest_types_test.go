package api

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testFixtureRoundTrip asserts that unmarshaling a captured Home Assistant
// response into v and marshaling it back reproduces the exact same JSON, i.e.
// the Go types neither drop nor distort any field.
func testFixtureRoundTrip(t *testing.T, fixture string, v any) {
	t.Helper()
	raw, err := os.ReadFile(fixture)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, v))
	remarshaled, err := json.Marshal(v)
	require.NoError(t, err)
	assert.JSONEq(t, string(raw), string(remarshaled))
}

// Fixtures captured from a real Home Assistant 2025.12 instance (the pinned
// integration test image).
func TestServicesFixtureRoundTrip(t *testing.T) {
	testFixtureRoundTrip(t, "testdata/services.json", &[]Service{})
}

func TestStatesFixtureRoundTrip(t *testing.T) {
	testFixtureRoundTrip(t, "testdata/states.json", &[]StateEntry{})
}

func TestStringListJSON(t *testing.T) {
	single := &StringList{}
	require.NoError(t, json.Unmarshal([]byte(`"zone"`), single))
	assert.Equal(t, []string{"zone"}, single.Values)
	encoded, err := json.Marshal(single)
	require.NoError(t, err)
	assert.Equal(t, `"zone"`, string(encoded))

	list := &StringList{}
	require.NoError(t, json.Unmarshal([]byte(`["light","switch"]`), list))
	assert.Equal(t, []string{"light", "switch"}, list.Values)
	encoded, err = json.Marshal(list)
	require.NoError(t, err)
	assert.Equal(t, `["light","switch"]`, string(encoded))
}
