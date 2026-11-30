package model

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// BuildAll builds the package of every domain of the spec, whether or not it
// has a curation entry, except those listed unsupported with a reason. Neither
// list may name a domain core no longer has. All failures are reported
// together.
func BuildAll(s *spec.Spec, services spec.Services, curation map[string]curate.Domain, unsupported map[string]string) ([]*Package, error) {
	packages := []*Package{}
	failures := []error{}
	documented := map[string]bool{}
	for _, domain := range s.Domains {
		documented[domain.Kind] = true
		domainCuration, curated := curation[domain.Kind]
		reason, excluded := unsupported[domain.Kind]
		switch {
		case curated && excluded:
			failures = append(failures, fmt.Errorf("%s is both curated and listed unsupported", domain.Kind))
		case excluded && reason == "":
			failures = append(failures, fmt.Errorf("%s is listed unsupported without a reason", domain.Kind))
		case excluded:
		case domain.Entity == nil && domain.MQTT == nil:
			failures = append(failures, fmt.Errorf("the spec has nothing to generate %s from: list it unsupported with a reason", domain.Kind))
		default:
			built, err := Build(domain, services[domain.Kind], domainCuration)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			packages = append(packages, built)
		}
	}
	listed := slices.Concat(slices.Collect(maps.Keys(curation)), slices.Collect(maps.Keys(unsupported)))
	slices.Sort(listed)
	for _, kind := range listed {
		if !documented[kind] {
			failures = append(failures, fmt.Errorf("%s is listed in curate, but upstream no longer lists it", kind))
		}
	}
	return packages, errors.Join(failures...)
}

// Build builds the package of one domain. services is the domain's part of the
// service catalog.
func Build(domain spec.Domain, services map[string]spec.Service, curation curate.Domain) (*Package, error) {
	b := newBuilder(domain, services, curation)
	b.pkg.Links = b.links()
	steps := []func() error{
		b.buildEnums,
		b.buildTypes,
		b.buildConfig,
		b.buildController,
		b.buildDevice,
		b.documentAttributes,
		b.documentConfig,
		b.checkCurationUsed,
		b.checkIdentifiers,
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, fmt.Errorf("%s: %w", domain.Kind, err)
		}
	}
	return b.pkg, nil
}

// builder carries one domain through the steps of Build.
type builder struct {
	kind     string
	typeName string
	domain   spec.Domain
	services map[string]spec.Service
	curation curate.Domain
	pkg      *Package
	used     usage

	// declared are the types the package declares; enumNames and structNames
	// map core's class names onto them.
	declared    map[string]bool
	enumNames   map[string]string
	structNames map[string]string
	attributes  attributeList
	// config indexes the options the controller and device may use, in the
	// order of configOrder; allConfig has every option.
	config      configIndex
	allConfig   configIndex
	configOrder []string

	// derived is how the entity is used, set once by buildController; empty
	// without an entity.
	derived interactions
}

// specMember is a member of a core enum.
type specMember = spec.Member

func newBuilder(domain spec.Domain, services map[string]spec.Service, curation curate.Domain) *builder {
	name := strings.ReplaceAll(domain.Kind, "_", "")
	if renamed, ok := packageNames[name]; ok {
		name = renamed
	}
	return &builder{
		kind:        domain.Kind,
		typeName:    strings.ReplaceAll(camelCase(domain.Kind), "_", ""),
		domain:      domain,
		services:    services,
		curation:    curation,
		pkg:         &Package{Domain: domain.Kind, Name: name},
		used:        usage{},
		declared:    map[string]bool{},
		enumNames:   map[string]string{},
		structNames: map[string]string{},
		config:      configIndex{},
		allConfig:   configIndex{},
	}
}

// packageNames are the packages whose domain is a Go keyword.
var packageNames = map[string]string{"switch": "switches", "select": "selects"}

// buildController derives the Entity: its capabilities, methods and state
// description. Domains without an entity class have none.
func (b *builder) buildController() error {
	if b.domain.Entity == nil {
		b.pkg.Doc = b.packageDoc()
		if len(b.services) > 0 {
			return fmt.Errorf("the service catalog has services, but the domain has no entity to call them on")
		}
		return nil
	}
	if err := b.checkServiceCatalog(); err != nil {
		return err
	}
	derived, err := deriveInteractions(b.source())
	if err != nil {
		return err
	}
	b.derived = derived
	b.pkg.Services = derived.ledger.services
	if err := b.deriveEntity(); err != nil {
		return err
	}
	// The option functions are known only now.
	b.pkg.Enums = yieldToOptions(b.pkg.Enums, derived.options, derived.capabilities)
	b.pkg.Doc = b.packageDoc()
	return nil
}

func (b *builder) checkServiceCatalog() error {
	switch {
	case len(b.services) == 0 && b.curation.NoServices == "":
		return fmt.Errorf("the service catalog (%s) has no services: load the integration and dump them, or set NoServices to the reason", spec.ServicesPath)
	case len(b.services) > 0 && b.curation.NoServices != "":
		return fmt.Errorf("NoServices is set, but the service catalog has services")
	}
	return nil
}
