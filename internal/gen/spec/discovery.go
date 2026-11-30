package spec

import (
	"fmt"
	"path/filepath"
)

// CoreDir holds what internal/gen/extract reads out of Home Assistant core
// inside the pinned image, relative to the repository root. It is written by
// `make fetch-spec`, never by hand.
const CoreDir = "internal/gen/spec/core"

// Discovery is the tables MQTT discovery payloads are read with.
type Discovery struct {
	// Abbreviations, DeviceAbbreviations and OriginAbbreviations map the short
	// option names of discovery payloads to the full ones: for options, for
	// the device block and for the origin block.
	Abbreviations       map[string]string `json:"abbreviations"`
	DeviceAbbreviations map[string]string `json:"deviceAbbreviations"`
	OriginAbbreviations map[string]string `json:"originAbbreviations"`
	// SharedOptions are the options a device-based discovery payload sets for
	// all of its components.
	SharedOptions []string `json:"sharedOptions"`
	// SupportedComponents are the platforms a component may name, and
	// EntityPlatforms those of them that are entities.
	SupportedComponents []string `json:"supportedComponents"`
	EntityPlatforms     []string `json:"entityPlatforms"`
}

// LoadDiscovery reads the discovery tables stored under dir.
func LoadDiscovery(dir string) (Discovery, error) {
	var d Discovery
	if err := readJSON(filepath.Join(dir, "discovery.json"), &d); err != nil {
		return d, err
	}
	for name, empty := range map[string]bool{
		"abbreviations": len(d.Abbreviations) == 0, "deviceAbbreviations": len(d.DeviceAbbreviations) == 0,
		"originAbbreviations": len(d.OriginAbbreviations) == 0, "sharedOptions": len(d.SharedOptions) == 0,
		"supportedComponents": len(d.SupportedComponents) == 0, "entityPlatforms": len(d.EntityPlatforms) == 0,
	} {
		if empty {
			return d, fmt.Errorf("%s: %s is empty: run `make fetch-spec`", dir, name)
		}
	}
	return d, nil
}
