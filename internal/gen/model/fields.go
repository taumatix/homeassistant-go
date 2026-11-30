package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// attribute is a state attribute as the capabilities see it.
type attribute struct {
	// wire is the key Home Assistant publishes, property the Python property
	// without the native_ prefix integrations provide values under.
	wire, property string
	specType       string
	field          Field
}

// buildTypes declares the Attributes and the structures.
func (b *builder) buildTypes() error {
	entity := b.domain.Entity
	if entity == nil {
		return nil
	}
	structs, err := b.wireStructs()
	if err != nil {
		return err
	}
	for _, s := range structs {
		name := b.typeNameOf(s.Name)
		if b.declared[name] {
			return fmt.Errorf("the structure %s is named like another type", s.Name)
		}
		b.structNames[s.Name] = name
		b.declared[name] = true
	}
	failures := []error{b.buildAttributes()}
	for _, s := range structs {
		built := Struct{
			Name: b.structNames[s.Name],
			Doc:  []string{fmt.Sprintf("%s is core's %s.", b.structNames[s.Name], s.Name), "", "See: " + b.url("")},
		}
		for _, f := range s.Fields {
			fieldType, err := b.goType(f.Type)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s.%s: %w", s.Name, f.Name, err))
				continue
			}
			built.Fields = append(built.Fields, Field{
				Name: camelCase(f.Name), JSON: f.Name, Type: optional(fieldType, f.Nullable),
				Doc: fmt.Sprintf("is the %q key.", f.Name),
			})
		}
		sortFields(built.Fields)
		b.pkg.Structs = append(b.pkg.Structs, built)
	}
	slices.SortFunc(b.pkg.Structs, func(a, b Struct) int { return strings.Compare(a.Name, b.Name) })
	return errors.Join(failures...)
}

// wireStructs are the structures which can travel: not one holding a Python
// object, nor one referring to such a structure. Each of the others needs a
// SkipStructs entry.
func (b *builder) wireStructs() ([]spec.Struct, error) {
	stuck := map[string]string{}
	for _, s := range b.domain.Entity.Structs {
		if s.NotOnTheWire != "" {
			stuck[s.Name] = s.NotOnTheWire
		}
	}
	for changed := true; changed; {
		changed = false
		for _, s := range b.domain.Entity.Structs {
			for _, f := range s.Fields {
				other := structReference(f.Type)
				if stuck[s.Name] == "" && stuck[other] != "" {
					stuck[s.Name], changed = f.Name+" refers to "+other, true
				}
			}
		}
	}
	kept := []spec.Struct{}
	failures := []error{}
	for _, s := range b.domain.Entity.Structs {
		if stuck[s.Name] == "" {
			kept = append(kept, s)
			continue
		}
		if reason, ok := lookup(b.used, "SkipStructs", b.curation.SkipStructs, s.Name); !ok || reason == "" {
			failures = append(failures, fmt.Errorf("the structure %s has no Go type (%s): add it to curate SkipStructs with the reason", s.Name, stuck[s.Name]))
		}
	}
	return kept, errors.Join(failures...)
}

// structReference is the structure a spec type refers to, "" for none.
func structReference(specType string) string {
	_, name, ok := strings.Cut(specType, "struct:")
	if !ok {
		return ""
	}
	return strings.TrimRight(name, "]")
}

func sortFields(fields []Field) {
	// Fields are ordered by name, which fixes the key order of the JSON.
	slices.SortStableFunc(fields, func(a, b Field) int { return strings.Compare(a.JSON, b.JSON) })
}

// attributeName names an attribute after its property, which is more telling
// than the wire key (climate: "temperature" is TargetTemperature). Two
// attributes read from one property keep their wire names.
func attributeNames(attributes []spec.Attribute) map[string]string {
	uses := map[string]int{}
	for _, a := range attributes {
		uses[camelCase(property(a))]++
	}
	names := map[string]string{}
	for _, a := range attributes {
		name := camelCase(property(a))
		if uses[name] > 1 {
			name = camelCase(a.Name)
		}
		names[a.Name] = name
	}
	return names
}

func property(a spec.Attribute) string { return strings.TrimPrefix(a.Property, "native_") }

func (b *builder) buildAttributes() error {
	names := attributeNames(b.domain.Entity.Attributes)
	built := &Struct{
		Name: "Attributes",
		Doc: []string{
			fmt.Sprintf("Attributes are the state attributes of a %s entity, under the names Home Assistant publishes them with.", b.kind),
			"", "See: " + b.url(""),
		},
	}
	failures := []error{}
	for _, a := range b.domain.Entity.Attributes {
		fieldType, err := b.attributeType(a)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		field := Field{Name: names[a.Name], JSON: a.Name, Type: fieldType, Doc: attributeDoc(a)}
		built.Fields = append(built.Fields, field)
		b.attributes = append(b.attributes, attribute{
			wire: a.Name, property: property(a), specType: a.Type, field: field,
		})
	}
	sortFields(built.Fields)
	b.pkg.Attributes = built
	return errors.Join(failures...)
}

// attributeType is the type core's code gives the attribute, else the curated
// one.
func (b *builder) attributeType(a spec.Attribute) (curate.Type, error) {
	adjust, curated := lookup(b.used, "Attributes", b.curation.Attributes, a.Name)
	switch {
	case curated && a.Unresolved == "":
		return curate.Type{}, fmt.Errorf("attribute %s: core types it %s now: remove the curated entry", a.Name, a.Type)
	case curated && adjust.Reason == "":
		return curate.Type{}, fmt.Errorf("attribute %s: the curated type %s has no reason", a.Name, adjust.Type)
	case curated:
		return adjust.Type, nil
	case a.Unresolved != "":
		return curate.Type{}, fmt.Errorf("attribute %s has no type (%s): give one in curate Attributes with a reason", a.Name, a.Unresolved)
	}
	fieldType, err := b.goType(a.Type)
	if err != nil {
		return curate.Type{}, fmt.Errorf("attribute %s: %w", a.Name, err)
	}
	// The flags are never behind a pointer: none is the zero value.
	if a.Type == "flags" {
		return fieldType, nil
	}
	return optional(fieldType, a.Nullable), nil
}

func attributeDoc(a spec.Attribute) string {
	doc := fmt.Sprintf("is the %q attribute", a.Name)
	if a.Description != "" {
		doc += fmt.Sprintf(" (%s)", a.Description)
	}
	return doc + "."
}

// url is where Home Assistant documents the integration; suffix is ".mqtt" for
// its MQTT platform.
func (b *builder) url(suffix string) string {
	return "https://www.home-assistant.io/integrations/" + b.kind + suffix + "/"
}

type attributeList []attribute

// by returns the first attribute match accepts, nil for none.
func (l attributeList) by(match func(attribute) bool) *attribute {
	i := slices.IndexFunc(l, match)
	if i < 0 {
		return nil
	}
	return &l[i]
}
