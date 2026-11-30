// Command generate writes the domain packages (domains/...), icons/, the MQTT
// discovery tables and the documentation site (docs/) from the committed spec,
// the service catalog and the curation. It is offline: `make fetch-spec`
// refreshes the spec and `make services-catalog` the catalog. Run it from the
// repository root.
package main

import (
	"flag"
	"log"
	"path/filepath"

	"github.com/taumatix/homeassistant-go/internal/docsite"
	"github.com/taumatix/homeassistant-go/internal/gen/curate"
	"github.com/taumatix/homeassistant-go/internal/gen/emit"
	"github.com/taumatix/homeassistant-go/internal/gen/model"
	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

func main() {
	out := flag.String("out", ".", "directory to write the generated files under")
	flag.Parse()
	rendered, err := render(".")
	if err != nil {
		log.Fatalf("Failed to generate: %v", err)
	}
	if err := emit.Write(*out, rendered.code); err != nil {
		log.Fatalf("Failed to write the generated code: %v", err)
	}
	if err := docsite.Write(*out, rendered.site); err != nil {
		log.Fatalf("Failed to write the documentation site: %v", err)
	}
}

// generated is everything one run writes, keyed by path relative to the
// repository root.
type generated struct{ code, site map[string][]byte }

// render generates every file from the inputs of the repository at root.
func render(root string) (generated, error) {
	none := generated{}
	documented, err := spec.Load(filepath.Join(root, spec.CoreDir))
	if err != nil {
		return none, err
	}
	services, err := spec.LoadServices(filepath.Join(root, spec.ServicesPath))
	if err != nil {
		return none, err
	}
	packages, err := model.BuildAll(documented, services, curate.Domains, curate.Unsupported)
	if err != nil {
		return none, err
	}
	discovery, err := spec.LoadDiscovery(filepath.Join(root, spec.CoreDir))
	if err != nil {
		return none, err
	}
	code, err := emit.Render(packages, documented.Icons, discovery)
	if err != nil {
		return none, err
	}
	// The pages describe the code of this run, not the one on disk.
	site, err := docsite.Render(root, code)
	if err != nil {
		return none, err
	}
	return generated{code: code, site: site}, nil
}
