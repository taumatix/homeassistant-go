package model

import (
	"fmt"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
)

// specTypes maps the scalar and shared types of the spec.
var specTypes = map[string]curate.Type{
	"string":          curate.String,
	"int":             curate.Int,
	"float":           curate.Float,
	"bool":            curate.Bool,
	"any":             curate.Any,
	"datetime":        curate.Shared("DateTime"),
	"date":            curate.Shared("Date"),
	"template":        curate.Shared("Template"),
	"icon":            curate.Shared("Icon"),
	"publish-topic":   curate.String,
	"subscribe-topic": curate.String,
	"device":          curate.Shared("MQTTDeviceDetails"),
	"origin":          curate.Shared("DeviceOrigin"),
	"availability":    curate.Shared("MQTTAvailability"),
}

// goType is the Go type of a spec type. An enum the package does not declare
// belongs to another component and travels as a string.
func (b *builder) goType(specType string) (curate.Type, error) {
	if inner, ok := wrapped(specType, "list"); ok {
		element, err := b.element(inner)
		return element.List(), err
	}
	if inner, ok := wrapped(specType, "map"); ok {
		value, err := b.element(inner)
		return value.Dict(), err
	}
	if name, ok := strings.CutPrefix(specType, "enum:"); ok {
		if local, declared := b.enumNames[name]; declared {
			return curate.Local(local), nil
		}
		return curate.String, nil
	}
	if name, ok := strings.CutPrefix(specType, "struct:"); ok {
		if local, declared := b.structNames[name]; declared {
			return curate.Local(local), nil
		}
		return curate.Type{}, fmt.Errorf("the structure %s is not declared", name)
	}
	if specType == "flags" {
		if !b.declared[featureType] {
			return curate.Type{}, fmt.Errorf("the spec declares no feature flags")
		}
		return curate.Local(featureType), nil
	}
	if t, ok := specTypes[specType]; ok {
		return t, nil
	}
	return curate.Type{}, fmt.Errorf("the spec type %q has no Go type", specType)
}

// element types a member of a list or map. A collection of collections is a
// collection of anything.
func (b *builder) element(specType string) (curate.Type, error) {
	t, err := b.goType(specType)
	if err == nil && (t.Slice || t.Map) {
		return curate.Any, nil
	}
	return t, err
}

func wrapped(specType, wrapper string) (string, bool) {
	inner, ok := strings.CutPrefix(specType, wrapper+"[")
	if !ok {
		return "", false
	}
	return strings.CutSuffix(inner, "]")
}

// optional puts a type behind a pointer when the value may be absent. A slice
// already may be nil, but one that may be null stays distinguishable from an
// empty one.
func optional(t curate.Type, nullable bool) curate.Type {
	if nullable && t != curate.Any {
		return t.Opt()
	}
	return t
}
