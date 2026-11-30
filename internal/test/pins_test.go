package test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pinned returns the first group of the pattern in the file.
func pinned(t *testing.T, file, pattern string) string {
	t.Helper()
	content, err := os.ReadFile(file)
	require.NoError(t, err)
	match := regexp.MustCompile(pattern).FindSubmatch(content)
	require.NotNil(t, match, "%s does not pin Home Assistant as %s", file, pattern)
	return string(match[1])
}

// The Home Assistant pin is written in four places; they must name one release.
func TestHomeAssistantPinsAgree(t *testing.T) {
	want := pinned(t, filepath.Join(testdataDir(), "homeassistant", "Dockerfile"), `(?m)^ARG HA_VERSION=(\S+)$`)

	assert.Equal(t, want, pinned(t, filepath.Join(testdataDir(), "docker-compose.yaml"), `HA_GO_TEST_HA_TAG:-([^}]+)\}`))
	assert.Equal(t, want, pinned(t, filepath.Join(testdataDir(), "container.sh"), `HA_GO_TEST_HA_TAG:-([^}]+)\}`))
	assert.Equal(t, want, pinned(t, "../../UPSTREAM.md", `"ghcr\.io/home-assistant/home-assistant:([^"]+)"`))
	// What was extracted from core came from that release.
	assert.Equal(t, want, pinned(t, "../gen/spec/core/manifest.json", `"homeAssistantVersion": "([^"]+)"`))
}
