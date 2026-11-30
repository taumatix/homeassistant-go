package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/internal/gen/emit"
)

const repositoryRoot = "../.."

// The checked-in files are exactly what the generator makes of the committed
// inputs: the same set of files with the same bytes. This is what
// `make generate-check` verifies, for every domain, as part of `go test`; it
// replaces a golden copy of one domain.
func TestCheckedInFilesAreWhatTheGeneratorMakes(t *testing.T) {
	rendered, err := render(repositoryRoot)
	require.NoError(t, err)

	checkedIn, err := emit.Generated(repositoryRoot)
	require.NoError(t, err)

	names := []string{}
	for name := range rendered {
		names = append(names, name)
	}
	slices.Sort(names)
	slices.Sort(checkedIn)
	require.Equal(t, names, checkedIn, "run `make generate`")
	for _, name := range names {
		content, err := os.ReadFile(filepath.Join(repositoryRoot, name))
		require.NoError(t, err)
		assert.Equal(t, string(content), string(rendered[name]), "%s is stale: run `make generate`", name)
	}
}
