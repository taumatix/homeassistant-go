package spec_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// The extractor only runs inside the Home Assistant image, so it is checked by
// what it wrote: entries known from core, and the relations between the tables.
// `make core-drift` re-runs it, and internal/test checks the release it ran on.
func TestExtractedDiscoveryTables(t *testing.T) {
	tables, err := spec.LoadDiscovery(filepath.Join("..", "..", "..", spec.CoreDir))
	require.NoError(t, err)

	for short, full := range map[string]string{"stat_t": "state_topic", "cmps": "components", "p": "platform", "o": "origin", "dev": "device"} {
		assert.Equal(t, full, tables.Abbreviations[short], short)
	}
	assert.Equal(t, "identifiers", tables.DeviceAbbreviations["ids"])
	assert.Equal(t, "support_url", tables.OriginAbbreviations["url"])
	assert.Contains(t, tables.SharedOptions, "state_topic")
	assert.Subset(t, tables.SupportedComponents, tables.EntityPlatforms)
	assert.Contains(t, tables.SupportedComponents, "tag")
	assert.NotContains(t, tables.EntityPlatforms, "tag")
}

func TestLoadDiscoveryRefusesAnEmptyTable(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "discovery.json"), []byte(`{"abbreviations":{"a":"b"}}`), 0o600))

	_, err := spec.LoadDiscovery(dir)
	assert.ErrorContains(t, err, "is empty")
}
