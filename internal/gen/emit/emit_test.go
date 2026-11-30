package emit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func TestWriteDeletesStaleGeneratedFilesAndKeepsTheOthers(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "domains/gone/entity.go", Header+"\n\npackage gone\n")
	writeFile(t, root, "domains/kept/device.go", Header+"\n\npackage kept\n")
	writeFile(t, root, "domains/kept/extra_test.go", "package kept_test\n")

	require.NoError(t, Write(root, map[string][]byte{"domains/kept/entity.go": []byte(Header + "\n\npackage kept\n")}))

	assert.NoDirExists(t, filepath.Join(root, "domains", "gone"))
	assert.NoFileExists(t, filepath.Join(root, "domains", "kept", "device.go"))
	assert.FileExists(t, filepath.Join(root, "domains", "kept", "extra_test.go"))
	generated, err := Generated(root)
	require.NoError(t, err)
	assert.Equal(t, []string{"domains/kept/entity.go"}, generated)
}

func TestImportsAreThoseTheBodyRefersTo(t *testing.T) {
	imports, err := importsOf(`
type Config struct{ Icon *ha.Icon }
func f(entity *Config) { _ = entity.Icon; _ = strings.ToLower("") }
`)

	require.NoError(t, err)
	assert.Equal(t, []importSpec{
		{name: "ha", path: "github.com/taumatix/homeassistant-go"},
		{name: "strings", path: "strings"},
	}, imports)
}

func TestCommentWrapsAndSeparatesParagraphs(t *testing.T) {
	long := "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen"

	assert.Equal(t,
		"// one two three four five six seven eight nine ten eleven twelve thirteen\n// fourteen fifteen sixteen\n//\n// next",
		comment(long, "", "next"))
}

func TestIconNamesThatCollideAreRefused(t *testing.T) {
	_, err := iconsSource([]string{"a-b", "a_b"})

	require.ErrorContains(t, err, "AB")
}
