package model

import (
	"fmt"
	"slices"
	"strings"
)

// Link is a page of Home Assistant's own documentation about a domain.
type Link struct{ Title, URL string }

// links are the pages Home Assistant publishes about the domain. The URLs
// follow its naming; curation says which of them it does not publish, and
// `make docs-links` checks the rest.
func (b *builder) links() []Link {
	links := []Link{}
	if b.curation.NoIntegrationPage == "" {
		links = append(links, Link{"Integration", b.url("")})
	}
	if b.domain.MQTT != nil {
		links = append(links, Link{"MQTT discovery", b.url(".mqtt")})
	}
	if b.domain.Entity != nil && b.curation.NoDeveloperPage == "" {
		slug := strings.ReplaceAll(b.kind, "_", "-")
		links = append(links, Link{"Entity model (developers)", "https://contributors.home-assistant.io/core/entities/" + slug + "/"})
	}
	return links
}

// seeAlso is the "See:" paragraph pointing at the integration's page, empty
// where Home Assistant publishes none.
func (b *builder) seeAlso() []string {
	if b.curation.NoIntegrationPage != "" {
		return nil
	}
	return []string{"", "See: " + b.url("")}
}

// documentAttributes says where each attribute comes from over MQTT.
func (b *builder) documentAttributes() error {
	if b.pkg.Attributes == nil {
		return nil
	}
	sources := map[string][]string{}
	if b.pkg.Entity != nil && b.pkg.Config != nil {
		for _, topic := range b.pkg.Entity.Description.Topics {
			if topic.Decoder != nil && topic.Decoder.Attribute != "" {
				sources[topic.Decoder.Attribute] = append(sources[topic.Decoder.Attribute], topic.TopicKey)
			}
		}
		for _, seed := range b.pkg.Entity.Description.Seeds {
			sources[seed.Attribute] = append(sources[seed.Attribute], "the "+seed.ConfigKey+" option")
		}
	}
	for i, field := range b.pkg.Attributes.Fields {
		usage := []string{}
		if field.Type.Name == featureType {
			usage = append(usage, "A set of "+featureType+" flags.")
		}
		if from := sources[field.JSON]; len(from) > 0 {
			usage = append(usage, "Over MQTT it comes from "+listOf(from)+".")
		}
		b.pkg.Attributes.Fields[i].Usage = usage
	}
	return nil
}

// documentConfig says, on each discovery option,what the controller and the
// served device do with it. Every sentence is read from what was derived, so it
// cannot describe behaviour the generated code does not have.
func (b *builder) documentConfig() error {
	if b.pkg.Config == nil {
		return nil
	}
	usage := map[string][]string{}
	say := func(key, format string, args ...any) {
		if key == "" {
			return
		}
		sentence := fmt.Sprintf(format, args...)
		if !slices.Contains(usage[key], sentence) {
			usage[key] = append(usage[key], sentence)
		}
	}
	keys := map[string]string{}
	for _, field := range b.pkg.Config.Fields {
		keys[field.Name] = field.JSON
	}
	b.documentController(say)
	b.documentDevice(say, keys)
	b.documentUnused(say)
	for i, field := range b.pkg.Config.Fields {
		b.pkg.Config.Fields[i].Usage = usage[field.JSON]
	}
	return nil
}

type sayFunc func(key, format string, args ...any)

func (b *builder) documentController(say sayFunc) {
	entity := b.pkg.Entity
	if entity == nil {
		return
	}
	for _, method := range entity.Methods {
		for _, publish := range method.Publishes {
			say(publish.TopicKey, "Entity.%s publishes to it.", method.Name)
			say(publish.PayloadKey, "Entity.%s publishes it.", method.Name)
			say(publish.TemplateKey,
				"Only Home Assistant renders templates: with it set, Entity refuses to publish to %s.", publish.TopicKey)
		}
	}
	for _, topic := range entity.Description.Topics {
		switch {
		case topic.Decoder == nil:
			say(topic.TopicKey, "Over MQTT, Entity watches it but does not decode its payload.")
		case topic.Decoder.Attribute == "":
			say(topic.TopicKey, "Over MQTT, Entity reads the entity state from it.")
		default:
			say(topic.TopicKey, "Over MQTT, Entity reads the %q attribute from it.", topic.Decoder.Attribute)
		}
		say(topic.TemplateKey,
			"Only Home Assistant renders templates: with it set, Entity skips %s when reading state.", topic.TopicKey)
		if topic.Decoder != nil && topic.Decoder.Power != nil {
			for _, setting := range []Setting{topic.Decoder.Power.On, topic.Decoder.Power.Off} {
				for _, key := range setting.Keys() {
					say(key, "Entity compares what %s says with it.", topic.TopicKey)
				}
			}
		}
	}
	if entity.Description.ValueTemplate {
		say("value_template",
			"It applies to every state topic without a template of its own; Entity skips those topics when reading state.")
	}
	for _, seed := range entity.Description.Seeds {
		say(seed.ConfigKey, "Over MQTT, Entity reports it as the %q attribute.", seed.Attribute)
	}
}

// documentDevice describes the served side. keys maps a Config field name to
// its option.
func (b *builder) documentDevice(say sayFunc, keys map[string]string) {
	device := b.pkg.Device
	if device == nil {
		return
	}
	for _, callback := range device.Callbacks {
		topic := keys[callback.Topic.Field]
		say(topic, "Device.%s receives what is published to it.", callback.Method)
		for _, setting := range []Setting{callback.On, callback.Off} {
			if setting.Key != "" {
				say(setting.Key, "Device.%s matches the received payload against it.", callback.Method)
			}
		}
	}
	for _, report := range device.Reports {
		say(keys[report.Topic.Field], "Device.%s publishes to it.", report.Method)
		for _, setting := range []Setting{report.On, report.Off} {
			if setting.Key != "" {
				say(setting.Key, "Device.%s publishes it.", report.Method)
			}
		}
	}
	for _, option := range device.Options {
		for _, field := range option.Fields {
			say(keys[field.Field], "Set it with %s.", option.Name)
		}
	}
	for _, group := range device.Defaults {
		condition := ""
		if len(group.Gates) > 0 {
			condition = " when " + joinKeys(keys, group.Gates, " or ") + " is set"
		}
		if len(group.Unless) > 0 {
			condition = " unless " + joinKeys(keys, group.Unless, " or ") + " is set"
		}
		for _, topic := range group.Topics {
			say(keys[topic.Field.Field], "NewDevice defaults it to <base>/%s%s.", topic.Suffix, condition)
		}
	}
}

func joinKeys(keys map[string]string, refs []ConfigRef, separator string) string {
	names := make([]string, len(refs))
	for i, ref := range refs {
		names[i] = keys[ref.Field]
	}
	return strings.Join(names, separator)
}

// documentUnused gives each topic option no method or state reads the ledger's
// reason.
func (b *builder) documentUnused(say sayFunc) {
	unused := b.derived.ledger.unusedTopics
	for _, key := range sortedKeys(unused) {
		say(key, "The library does not use it: %s.", strings.TrimSuffix(unused[key], "."))
	}
}
