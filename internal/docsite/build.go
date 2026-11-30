// Package docsite renders the documentation site served at
// homeassistant-go.taumatix.dev, which cmd/generate commits under docs/. The entity reference is read from the
// generated packages and the generator's model, so it says what the code does;
// the guides quote compiled, tested examples.
package docsite

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
	"github.com/taumatix/homeassistant-go/internal/gen/model"
	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

const (
	module = "github.com/taumatix/homeassistant-go"
	// Host is where the site is served.
	Host = "homeassistant-go.taumatix.dev"
	// source holds the site's templates, guides and assets.
	source = "internal/docsite"
)

// Guide is one hand-written page.
type Guide struct{ Slug, Title, Summary string }

// Guides are the hand-written pages, in reading order. Each has a fragment of
// that name under content/.
var Guides = []Guide{
	{"getting-started", "Getting started", "Install the module, get a token and send a first command."},
	{"control", "Control entities", "Read, command and watch entities over HTTP or MQTT with the same calls."},
	{"devices", "Serve your own devices", "Announce entities through MQTT discovery and answer Home Assistant's commands."},
	{"discovery", "MQTT discovery", "What the client reads, which topics it needs, and its limits."},
	{"rest-websocket", "REST and WebSocket", "Call Home Assistant's APIs directly and subscribe to events."},
	{"operating", "Running in production", "Reconnects, errors that have no caller, ordering and broker limits."},
	{"testing", "Testing your code", "Fake Home Assistant above the wire or at it."},
}

// Domain is one entity domain as the site presents it.
type Domain struct {
	Kind, Package, ImportPath string
	Synopsis                  string
	Overview                  template.HTML
	Links                     []model.Link
	// HTTP and MQTT say how Entity reaches Home Assistant; Serves that there is
	// a Device; Config that there is a discovery config.
	HTTP, MQTT, Serves, Config bool
	Commands                   []Command
	LeftOut                    []model.ServiceOutcome
	QuickStart                 []Snippet
	Sections                   []Section
}

// Command is one Entity method and how each transport carries it out.
type Command struct {
	Method string
	// Service is "domain.service", "" for a command only MQTT has.
	Service string
	// Topics are the discovery options published to, empty for a command only
	// HTTP has or in a domain without MQTT.
	Topics []string
}

// Snippet is a few lines of code with a title.
type Snippet struct{ Title, Code string }

// Site is everything every page can use.
type Site struct {
	HomeAssistant string
	Guides        []Guide
	Domains       []Domain
	// Controllable and Servable count domains with an Entity and a Device.
	Controllable, Servable int
}

type page struct {
	Site
	Title, Description, Path string
	// Nav is the section of the header the page belongs to.
	Nav    string
	Domain *Domain
	Guide  *Guide
	Body   template.HTML
	// Previous and Next are the neighbouring guides.
	Previous, Next *Guide
}

// Render prints every page of the site of the repository at root, keyed by
// slash separated path relative to it. code is the generated Go the entity pages
// describe, keyed the same way, so that one run of the generator cannot leave
// the pages a version behind the packages. The assets beside the pages are
// written by hand.
func Render(root string, code map[string][]byte) (map[string][]byte, error) {
	site, err := load(root, code)
	if err != nil {
		return nil, err
	}
	pages := []struct {
		file, template string
		data           page
	}{
		{"index.html", "home", page{Site: site, Path: "/",
			Title:       "homeassistant-go: Home Assistant, typed, in Go",
			Description: "A Go client for Home Assistant over REST, WebSocket and MQTT discovery, with a typed package for every entity domain."}},
		{"guides/index.html", "guides", page{Site: site, Path: "/guides/", Nav: "guides", Title: "Guides"}},
		{"entities/index.html", "entities", page{Site: site, Path: "/entities/", Nav: "entities", Title: "Entities",
			Description: "Every Home Assistant entity domain, and what the library offers for it."}},
		{"404.html", "notfound", page{Site: site, Path: "/404.html", Title: "Not found"}},
	}
	for i := range site.Domains {
		domain := &site.Domains[i]
		pages = append(pages, struct {
			file, template string
			data           page
		}{"entities/" + domain.Kind + "/index.html", "entity", page{
			Site: site, Path: "/entities/" + domain.Kind + "/", Nav: "entities", Domain: domain,
			Title: domain.Kind + " entities", Description: domain.Synopsis,
		}})
	}
	for i := range Guides {
		data := page{Site: site, Path: "/guides/" + Guides[i].Slug + "/", Nav: "guides", Guide: &Guides[i],
			Title: Guides[i].Title, Description: Guides[i].Summary}
		if i > 0 {
			data.Previous = &Guides[i-1]
		}
		if i+1 < len(Guides) {
			data.Next = &Guides[i+1]
		}
		if data.Body, err = guideBody(root, Guides[i].Slug, site); err != nil {
			return nil, err
		}
		pages = append(pages, struct {
			file, template string
			data           page
		}{"guides/" + Guides[i].Slug + "/index.html", "guide", data})
	}
	rendered := map[string][]byte{
		path.Join(Directory, "CNAME"):     []byte(Host + "\n"),
		path.Join(Directory, ".nojekyll"): {},
	}
	for _, p := range pages {
		content, err := render(root, p.template, p.data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.file, err)
		}
		rendered[path.Join(Directory, p.file)] = content
	}
	return rendered, nil
}

// Directory is where the site is committed and GitHub Pages serves it from.
const Directory = "docs"

// owned are the parts of Directory the generator alone writes. Everything else
// there is hand-written and left alone.
var owned = []string{"entities", "guides", "index.html", "404.html", "CNAME", ".nojekyll"}

// Committed lists the generated files of the site under root.
func Committed(root string) ([]string, error) {
	found := []string{}
	for _, name := range owned {
		err := filepath.WalkDir(filepath.Join(root, Directory, name), func(file string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil || entry.IsDir() {
				return err
			}
			relative, err := filepath.Rel(root, file)
			found = append(found, filepath.ToSlash(relative))
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return found, nil
}

// Write replaces the generated files of the site under root with pages.
func Write(root string, pages map[string][]byte) error {
	for _, name := range owned {
		if err := os.RemoveAll(filepath.Join(root, Directory, name)); err != nil {
			return err
		}
	}
	for name, content := range pages {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func load(root string, code map[string][]byte) (Site, error) {
	site := Site{Guides: Guides}
	upstream, err := spec.Load(filepath.Join(root, spec.CoreDir))
	if err != nil {
		return site, err
	}
	services, err := spec.LoadServices(filepath.Join(root, spec.ServicesPath))
	if err != nil {
		return site, err
	}
	packages, err := model.BuildAll(upstream, services, curate.Domains, curate.Unsupported)
	if err != nil {
		return site, err
	}
	if site.HomeAssistant, err = homeAssistantVersion(root); err != nil {
		return site, err
	}
	for _, p := range packages {
		domain, err := describe(p, code)
		if err != nil {
			return site, fmt.Errorf("%s: %w", p.Domain, err)
		}
		if domain.HTTP {
			site.Controllable++
		}
		if domain.Serves {
			site.Servable++
		}
		site.Domains = append(site.Domains, domain)
	}
	slices.SortFunc(site.Domains, func(a, b Domain) int { return strings.Compare(a.Kind, b.Kind) })
	return site, nil
}

func homeAssistantVersion(root string) (string, error) {
	content, err := os.ReadFile(filepath.Join(root, spec.CoreDir, "manifest.json"))
	if err != nil {
		return "", err
	}
	manifest := struct {
		Version string `json:"homeAssistantVersion"`
	}{}
	if err := json.Unmarshal(content, &manifest); err != nil {
		return "", err
	}
	if manifest.Version == "" {
		return "", fmt.Errorf("the spec manifest names no Home Assistant version")
	}
	return manifest.Version, nil
}

func describe(p *model.Package, code map[string][]byte) (Domain, error) {
	importPath := path.Join(module, "domains", p.Name)
	read, err := readPackage(code, path.Join("domains", p.Name), importPath)
	if err != nil {
		return Domain{}, err
	}
	domain := Domain{
		Kind: p.Domain, Package: p.Name, ImportPath: importPath,
		Overview: read.overview, Links: p.Links, Sections: read.sections,
		HTTP: p.Entity != nil, MQTT: p.Entity != nil && p.Config != nil,
		Serves: p.Device != nil, Config: p.Config != nil,
		Synopsis:   synopsis(p),
		QuickStart: quickStart(p),
	}
	if p.Entity != nil {
		for _, method := range p.Entity.Methods {
			command := Command{Method: method.Name}
			if method.Service != "" {
				command.Service = p.Domain + "." + method.Service
			}
			if p.Config != nil {
				for _, publish := range method.Publishes {
					command.Topics = append(command.Topics, publish.TopicKey)
				}
			}
			domain.Commands = append(domain.Commands, command)
		}
	}
	for _, outcome := range p.Services {
		if outcome.LeftOut != "" {
			domain.LeftOut = append(domain.LeftOut, outcome)
		}
	}
	return domain, nil
}

// synopsis says in one line what the domain's package offers.
func synopsis(p *model.Package) string {
	offers := []string{}
	switch {
	case p.Entity != nil && p.Config != nil:
		offers = append(offers, "control over HTTP and MQTT")
	case p.Entity != nil:
		offers = append(offers, "control over HTTP")
	}
	if p.Device != nil {
		offers = append(offers, "serve over MQTT discovery")
	}
	if p.Config != nil && p.Device == nil {
		offers = append(offers, "the MQTT discovery config")
	}
	return "Go types for Home Assistant's " + p.Domain + " domain: " + strings.Join(offers, ", ") + "."
}

// quickStart writes the shortest useful calls of a package. The tests compile
// every one of them.
func quickStart(p *model.Package) []Snippet {
	snippets := []Snippet{}
	if p.Entity != nil {
		transport := "client is an *api.Client"
		if p.Config != nil {
			transport = "client is an *api.Client or a connected *mqtt.Client"
		}
		lines := []string{
			"// " + transport,
			fmt.Sprintf("target := %s.Get(client, \"my_%s\")", p.Name, p.Domain),
			"state, err := target.State(ctx)",
		}
		for _, method := range p.Entity.Methods {
			// A command without a value compiles as it stands.
			if len(method.Params) == 0 && method.Service != "" {
				lines = append(lines, fmt.Sprintf("err = target.%s(ctx)", method.Name))
				break
			}
		}
		snippets = append(snippets, Snippet{"Control", strings.Join(lines, "\n")})
	}
	if p.Device != nil {
		snippets = append(snippets, Snippet{"Serve", strings.Join([]string{
			"// mqttClient is a connected *mqtt.Client",
			fmt.Sprintf("device, err := %s.NewDevice(ctx, mqttClient, \"my-%s\",", p.Name, strings.ReplaceAll(p.Domain, "_", "-")),
			fmt.Sprintf("\t%s.WithName(\"My %s\"),", p.Name, strings.ReplaceAll(p.Domain, "_", " ")),
			")",
		}, "\n")})
	}
	return snippets
}

func render(root, name string, data page) ([]byte, error) {
	directory := filepath.Join(root, source, "templates")
	templates, err := template.New("layout.html.tmpl").Funcs(template.FuncMap{
		"embedURL": embedURL,
		"join":     strings.Join,
	}).ParseFiles(filepath.Join(directory, "layout.html.tmpl"), filepath.Join(directory, name+".html.tmpl"))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := templates.Execute(&out, data); err != nil {
		return nil, err
	}
	return tidy(out.Bytes()), nil
}

// tidy drops the blank lines and trailing spaces the templates leave outside
// code, since the pages are committed and their diffs are reviewed.
func tidy(page []byte) []byte {
	kept := []string{}
	inCode := false
	for _, line := range strings.Split(string(page), "\n") {
		if strings.Contains(line, "<pre>") {
			inCode = true
		}
		if strings.Contains(line, "</pre>") {
			inCode = false
		}
		if !inCode {
			line = strings.TrimRight(line, " \t")
			if line == "" {
				continue
			}
		}
		kept = append(kept, line)
	}
	return []byte(strings.Join(kept, "\n") + "\n")
}

// embedURL is where pkg.go.dev documents an embedded type of this module, such
// as "*mqtt.Device".
func embedURL(embedded string) string {
	name := strings.TrimPrefix(embedded, "*")
	name, _, _ = strings.Cut(name, "[")
	pkg, symbol, ok := strings.Cut(name, ".")
	if !ok {
		return ""
	}
	return "https://pkg.go.dev/" + module + "/" + pkg + "#" + symbol
}
