// Command generate writes the domain packages (domains/...), icons/ and the MQTT
// discovery tables from the committed spec, the service catalog and the
// curation. It is offline: `make fetch-spec` refreshes the spec and `make
// services-catalog` the catalog. Run it from the repository root.
package main

import (
	"flag"
	"log"
	"path/filepath"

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
	if err := emit.Write(*out, rendered); err != nil {
		log.Fatalf("Failed to write the generated files: %v", err)
	}
}

// render generates every file from the inputs of the repository at root.
func render(root string) (map[string][]byte, error) {
	documented, err := spec.Load(filepath.Join(root, spec.CoreDir))
	if err != nil {
		return nil, err
	}
	services, err := spec.LoadServices(filepath.Join(root, spec.ServicesPath))
	if err != nil {
		return nil, err
	}
	packages, err := model.BuildAll(documented, services, curate.Domains, curate.Unsupported)
	if err != nil {
		return nil, err
	}
	discovery, err := spec.LoadDiscovery(filepath.Join(root, spec.CoreDir))
	if err != nil {
		return nil, err
	}
	return emit.Render(packages, documented.Icons, discovery)
}
