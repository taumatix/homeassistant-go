package model

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// configField is a field of the Config struct as the controller and device see
// it.
type configField struct {
	// goName is the struct field name, key the discovery option.
	goName string
	key    string
	typ    curate.Type
	option spec.Option
}

func (f configField) ref() ConfigRef { return ConfigRef{Field: f.goName, Type: f.typ} }

// defaultVariant is the variant the controller and device speak where a
// platform has several (light: basic, json, template). A platform without it
// uses the options of all its variants (infrared: emitter and receiver, which
// are two kinds of entity).
const defaultVariant = "basic"

// buildConfig types the MQTT discovery config and indexes it for the
// controller and device.
func (b *builder) buildConfig() error {
	platform := b.domain.MQTT
	if platform == nil {
		return nil
	}
	if len(platform.Fields) == 0 {
		return fmt.Errorf("the MQTT platform has no options")
	}
	doc := []string{fmt.Sprintf("Config is the MQTT discovery config of %s.", b.kind)}
	if len(platform.Variants) > 0 {
		doc = append(doc, "", fmt.Sprintf("It has the options of every variant of the \"schema\" option: %s.", strings.Join(platform.Variants, ", ")))
	}
	doc = append(doc, "", "See: "+b.url(".mqtt"))
	config := &Struct{Name: "Config", Doc: doc}
	for _, option := range platform.Fields {
		fieldType, err := b.optionType(option)
		if err != nil {
			return fmt.Errorf("option %s: %w", option.Name, err)
		}
		field := Field{
			Name: camelCase(option.Name), JSON: option.Name, Type: fieldType,
			Doc: optionDoc(option), Default: defaultText(option.Default),
		}
		config.Fields = append(config.Fields, field)
		b.allConfig[option.Name] = configField{goName: field.Name, key: option.Name, typ: fieldType, option: option}
	}
	sortFields(config.Fields)
	b.pkg.Config = config
	return b.indexConfig()
}

// optionType is the Go type of a discovery option: a pointer unless core
// requires it, and never one for a list.
func (b *builder) optionType(option spec.Option) (curate.Type, error) {
	// Every device_class is one of the domain's DeviceClass enum.
	if option.Name == "device_class" && b.declared["DeviceClass"] {
		return curate.Local("DeviceClass"), nil
	}
	t, err := b.goType(option.Type)
	if err != nil || t.Slice {
		return t, err
	}
	return optional(t, !option.Required || option.Nullable), nil
}

// optionDoc says what core's schema says of an option.
func optionDoc(option spec.Option) string {
	parts := []string{fmt.Sprintf("is the %q option.", option.Name)}
	if option.Description != "" {
		parts = append(parts, strings.TrimSuffix(option.Description, ".")+".")
	}
	if option.Required {
		parts = append(parts, "Required.")
	}
	if len(option.Variants) > 0 {
		parts = append(parts, fmt.Sprintf("Only in the %s variant.", strings.Join(option.Variants, " and ")))
	}
	if values := texts(option.Values); len(values) > 0 {
		parts = append(parts, "Allowed: "+strings.Join(values, ", ")+".")
	}
	return strings.Join(parts, " ")
}

func texts(values []json.RawMessage) []string {
	out := []string{}
	for _, v := range values {
		out = append(out, string(v))
	}
	return out
}

// defaultText renders a schema default, "" for none worth saying.
func defaultText(value json.RawMessage) string {
	switch text := string(value); text {
	case "", "null", "[]", "{}", `""`:
		return ""
	default:
		return text
	}
}

// indexConfig indexes the options the controller and device may use: those of
// the default variant, without the curated ignored topics.
func (b *builder) indexConfig() error {
	for _, option := range b.domain.MQTT.Fields {
		reason, ignored := lookup(b.used, "IgnoredTopics", b.curation.IgnoredTopics, option.Name)
		switch {
		case ignored && reason == "":
			return fmt.Errorf("IgnoredTopics %s has no reason", option.Name)
		case ignored:
			continue
		case len(option.Variants) > 0 && slices.Contains(b.domain.MQTT.Variants, defaultVariant) &&
			!slices.Contains(option.Variants, defaultVariant):
			continue
		}
		b.config[option.Name] = b.allConfig[option.Name]
		b.configOrder = append(b.configOrder, option.Name)
	}
	slices.Sort(b.configOrder)
	return nil
}

// configIndex indexes config fields by option name.
type configIndex map[string]configField

// require returns the named option, which what refers to.
func (c configIndex) require(what, key string) (configField, error) {
	field, ok := c[key]
	if !ok {
		return configField{}, fmt.Errorf("%s refers to the unknown option %q", what, key)
	}
	return field, nil
}

// optional returns the option of that name, nil when there is none.
func (c configIndex) optional(key string) *configField {
	if field, ok := c[key]; ok {
		return &field
	}
	return nil
}

// stringDefault is the schema default of a text option, "" for none.
func stringDefault(f configField) string {
	var value string
	if err := json.Unmarshal(f.option.Default, &value); err != nil {
		return ""
	}
	return value
}
