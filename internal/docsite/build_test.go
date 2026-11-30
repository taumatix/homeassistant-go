package docsite_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"html"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/internal/docsite"
)

const root = "../.."

// generatedCode is the committed domain packages, as the generator hands them to
// Render.
func generatedCode(t *testing.T) map[string][]byte {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "domains", "*", "*.go"))
	require.NoError(t, err)
	code := map[string][]byte{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		relative, err := filepath.Rel(root, file)
		require.NoError(t, err)
		code[filepath.ToSlash(relative)] = []byte(read(t, file))
	}
	return code
}

// built renders the site and lays it out as Pages serves it: the pages beside
// the hand-written assets.
func built(t *testing.T) string {
	t.Helper()
	pages, err := docsite.Render(root, generatedCode(t))
	require.NoError(t, err)
	directory := t.TempDir()
	require.NoError(t, docsite.Write(directory, pages))
	out := filepath.Join(directory, "docs")
	require.NoError(t, os.CopyFS(filepath.Join(out, "assets"), os.DirFS(filepath.Join(root, "docs", "assets"))))
	return out
}

func read(t *testing.T, file string) string {
	t.Helper()
	content, err := os.ReadFile(file)
	require.NoError(t, err)
	return string(content)
}

func specKinds(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "internal/gen/spec/core/domains/*.json"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	kinds := []string{}
	for _, file := range files {
		kinds = append(kinds, strings.TrimSuffix(filepath.Base(file), ".json"))
	}
	return kinds
}

func TestEveryDomainHomeAssistantHasGetsAPage(t *testing.T) {
	out := built(t)

	index := read(t, filepath.Join(out, "entities/index.html"))
	for _, kind := range specKinds(t) {
		assert.FileExists(t, filepath.Join(out, "entities", kind, "index.html"))
		assert.Contains(t, index, `href="/entities/`+kind+`/"`)
	}
}

// exported lists what a domain package offers, as the anchors its page must
// have. It reads the source on its own, so that it does not share the site's
// idea of what there is to document.
func exported(t *testing.T, directory string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(directory, "*.go"))
	require.NoError(t, err)
	names := []string{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		for _, declaration := range file.Decls {
			switch d := declaration.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				if d.Recv == nil {
					names = append(names, d.Name.Name)
					continue
				}
				receiver := d.Recv.List[0].Type
				if star, ok := receiver.(*ast.StarExpr); ok {
					receiver = star.X
				}
				if ident, ok := receiver.(*ast.Ident); ok && ident.IsExported() {
					names = append(names, ident.Name+"."+d.Name.Name)
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						if !s.Name.IsExported() {
							continue
						}
						names = append(names, s.Name.Name)
						if structure, ok := s.Type.(*ast.StructType); ok {
							for _, field := range structure.Fields.List {
								for _, n := range field.Names {
									if n.IsExported() {
										names = append(names, s.Name.Name+"."+n.Name)
									}
								}
							}
						}
					case *ast.ValueSpec:
						for _, n := range s.Names {
							// Domain is the page itself.
							if n.IsExported() && n.Name != "Domain" {
								names = append(names, n.Name)
							}
						}
					}
				}
			}
		}
	}
	return names
}

// packageName is the directory under domains/ of a domain: switch and select
// are Go keywords.
func packageName(kind string) string {
	switch kind {
	case "switch":
		return "switches"
	case "select":
		return "selects"
	}
	return strings.ReplaceAll(kind, "_", "")
}

func TestEveryExportedNameOfEveryDomainPackageIsOnItsPage(t *testing.T) {
	out := built(t)
	checked := 0
	for _, kind := range specKinds(t) {
		pkg := packageName(kind)
		page := read(t, filepath.Join(out, "entities", kind, "index.html"))
		for _, name := range exported(t, filepath.Join(root, "domains", pkg)) {
			assert.Contains(t, page, `id="`+name+`"`, "%s: %s is not on the page", kind, name)
			checked++
		}
	}
	assert.Greater(t, checked, 2000, "the walk found suspiciously little")
}

func TestAPageSaysWhatEachCommandDoesAndWhatIsMissing(t *testing.T) {
	out := built(t)

	climate := read(t, filepath.Join(out, "entities/climate/index.html"))
	assert.Contains(t, climate, "<code>climate.set_hvac_mode</code>")
	assert.Contains(t, climate, "<code>mode_command_topic</code>")
	assert.Contains(t, climate, `href="https://www.home-assistant.io/integrations/climate.mqtt/"`)
	assert.Contains(t, climate, `href="https://contributors.home-assistant.io/core/entities/climate/"`)

	camera := read(t, filepath.Join(out, "entities/camera/index.html"))
	assert.Contains(t, camera, "Services without a method")
	assert.Contains(t, camera, "<code>camera.snapshot</code>")
}

// The table already shows the name and key, so a description is core's label
// alone, however the comment was wrapped.
func TestAttributeDescriptionsDropWhatTheTableAlreadyShows(t *testing.T) {
	climate := read(t, filepath.Join(built(t), "entities/climate/index.html"))

	assert.True(t, regexp.MustCompile(`<p>Upper\s+target\s+temperature\.`).MatchString(climate), "no clean label")
	assert.False(t, strings.Contains(climate, "<p>("), "a label kept its parentheses")
	assert.False(t, strings.Contains(climate, "is the &quot;target_temp_high&quot; attribute"), "the opening is repeated")
}

func TestEveryLinkWithinTheSiteResolves(t *testing.T) {
	out := built(t)
	links := regexp.MustCompile(`(?:href|src)="(/[^"]*|#[^"]*)"`)
	checked := 0
	require.NoError(t, filepath.WalkDir(out, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(file, ".html") {
			return err
		}
		for _, match := range links.FindAllStringSubmatch(read(t, file), -1) {
			target, fragment, _ := strings.Cut(html.UnescapeString(match[1]), "#")
			destination := file
			if target != "" {
				destination = filepath.Join(out, filepath.FromSlash(target))
				if strings.HasSuffix(target, "/") {
					destination = filepath.Join(destination, "index.html")
				}
			}
			content, err := os.ReadFile(destination)
			if !assert.NoError(t, err, "%s links to %s", file, match[1]) {
				continue
			}
			if fragment != "" {
				assert.Contains(t, string(content), `id="`+fragment+`"`, "%s links to %s", file, match[1])
			}
			checked++
		}
		return nil
	}))
	assert.Greater(t, checked, 1000)
}

// The site shares docs/ with hand-written files, so writing it may only remove
// what it generates.
func TestWritingTheSiteRemovesStalePagesAndNothingElse(t *testing.T) {
	directory := t.TempDir()
	keep := []string{"docs/ARCHITECTURE.md", "docs/bugs/0001.md", "docs/assets/style.css"}
	stale := []string{"docs/entities/gone/index.html", "docs/guides/gone/index.html"}
	for _, name := range append(append([]string{}, keep...), stale...) {
		file := filepath.Join(directory, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	}
	pages := map[string][]byte{"docs/index.html": []byte("y"), "docs/entities/light/index.html": []byte("y")}

	require.NoError(t, docsite.Write(directory, pages))

	for _, name := range keep {
		assert.FileExists(t, filepath.Join(directory, name))
	}
	for _, name := range stale {
		assert.NoFileExists(t, filepath.Join(directory, name))
	}
	written, err := docsite.Committed(directory)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"docs/index.html", "docs/entities/light/index.html"}, written)
}

// Blank lines the templates leave behind would be noise in every review; those
// inside code are part of the code.
func TestPagesHaveNoBlankLinesOutsideCode(t *testing.T) {
	page := read(t, filepath.Join(built(t), "guides/devices/index.html"))
	inCode := false
	for number, line := range strings.Split(strings.TrimSuffix(page, "\n"), "\n") {
		if strings.Contains(line, "<pre>") {
			inCode = true
		}
		if !inCode {
			assert.NotEmpty(t, strings.TrimSpace(line), "line %d is blank", number+1)
		}
		if strings.Contains(line, "</pre>") {
			inCode = false
		}
	}
	assert.Contains(t, page, "\n\n", "the snippets keep their blank lines")
}

func TestTheSiteIsServedFromItsOwnDomain(t *testing.T) {
	assert.Equal(t, docsite.Host+"\n", read(t, filepath.Join(built(t), "CNAME")))
}

func TestEverySnippetIsUsedByAGuide(t *testing.T) {
	snippets, err := docsite.Snippets("examples/examples.go")
	require.NoError(t, err)
	guides := ""
	for _, guide := range docsite.Guides {
		guides += read(t, filepath.Join("content", guide.Slug+".html"))
	}

	for name := range snippets {
		assert.Contains(t, guides, `{{snippet "`+name+`"}}`, "no guide shows %s", name)
	}
}

func TestSnippetsRefuseUnbalancedMarkers(t *testing.T) {
	for name, source := range map[string]string{
		"never ends":          "// docs:begin a\nx()\n",
		"without a beginning": "// docs:end\n",
		"two snippets":        "// docs:begin a\nx()\n// docs:end\n// docs:begin a\ny()\n// docs:end\n",
	} {
		file := filepath.Join(t.TempDir(), "x.go")
		require.NoError(t, os.WriteFile(file, []byte(source), 0o600))

		_, err := docsite.Snippets(file)

		assert.ErrorContains(t, err, name)
	}
}

// Every page shows a quick start for its package; each must compile.
func TestEveryQuickStartCompiles(t *testing.T) {
	out := built(t)
	blocks := regexp.MustCompile(`(?s)<h4>(Control|Serve)</h4><pre><code>(.*?)</code></pre>`)
	imports := map[string]bool{}
	functions := []string{}
	for _, kind := range specKinds(t) {
		page := read(t, filepath.Join(out, "entities", kind, "index.html"))
		importPath := regexp.MustCompile(`import (?:&#34;|")(github\.com/[^"&]+)`).FindStringSubmatch(page)
		require.NotNil(t, importPath, kind)
		for _, block := range blocks.FindAllStringSubmatch(page, -1) {
			imports[importPath[1]] = true
			code := html.UnescapeString(block[2])
			use := "_, _ = state, err"
			if block[1] == "Serve" {
				use = "_, _ = device, err"
			}
			functions = append(functions, "func _(ctx context.Context, client entity.Transport, mqttClient *mqtt.Client) {\n"+code+"\n"+use+"\n}")
		}
	}
	require.Greater(t, len(functions), 60)

	source := "package quickstart\n\nimport (\n\t\"context\"\n\t\"github.com/taumatix/homeassistant-go/entity\"\n\t\"github.com/taumatix/homeassistant-go/mqtt\"\n"
	for path := range imports {
		source += "\t\"" + path + "\"\n"
	}
	source += ")\n\nvar _ *mqtt.Client\n\n" + strings.Join(functions, "\n\n") + "\n"

	absolute, err := filepath.Abs(root)
	require.NoError(t, err)
	temporary := t.TempDir()
	file := filepath.Join(temporary, "quickstart.go")
	require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
	overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{
		filepath.Join(absolute, "internal/docsite/quickstart/quickstart.go"): file,
	}})
	require.NoError(t, err)
	overlayFile := filepath.Join(temporary, "overlay.json")
	require.NoError(t, os.WriteFile(overlayFile, overlay, 0o600))

	command := exec.CommandContext(t.Context(), "go", "build", "-overlay", overlayFile, "./internal/docsite/quickstart")
	command.Dir = absolute
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
}

func TestCheckLinksReportsEveryKindOfBrokenLink(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/page":
			// home-assistant.io names its anchors instead of giving an id.
			_, _ = w.Write([]byte(`<h2 id="here">x</h2><a class="title-link" name="named" href="#named"></a>`))
		case "/moved":
			// A site which answers 200 on some other page hides a broken link.
			http.Redirect(w, r, "/page", http.StatusMovedPermanently)
		case "/slash":
			http.Redirect(w, r, "/slash/", http.StatusMovedPermanently)
		case "/slash/":
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	err := docsite.CheckLinks(t.Context(), server.Client(), []string{
		server.URL + "/page#here", server.URL + "/page#gone", server.URL + "/page#named",
		server.URL + "/moved", server.URL + "/missing", server.URL + "/slash",
	})

	require.Error(t, err)
	assert.ErrorContains(t, err, "/page#gone: the page has no #gone")
	assert.ErrorContains(t, err, "/moved: redirects to "+server.URL+"/page")
	assert.ErrorContains(t, err, "/missing: status 404")
	assert.NotContains(t, err.Error(), "#here")
	assert.NotContains(t, err.Error(), "#named")
	assert.NotContains(t, err.Error(), "/slash", "a trailing slash is the same page")
}
