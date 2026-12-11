package model

import (
	"fmt"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
)

// deriveEntity lowers the capabilities, setters and actions into the Entity's
// methods and state description.
func (b *builder) deriveEntity() error {
	entity := &Entity{StateEnum: b.derived.stateEnum(), ServiceOptions: slices.Clone(b.derived.options)}
	for _, c := range b.derived.capabilities {
		if c.command != nil {
			entity.Methods = append(entity.Methods, b.capabilityMethod(c))
		}
	}
	for _, setter := range b.curation.Setters {
		entity.Methods = append(entity.Methods, b.setterMethod(setter))
	}
	for _, a := range b.derived.actions {
		entity.Methods = append(entity.Methods, b.actionMethod(a))
	}
	slices.SortFunc(entity.ServiceOptions, func(a, b ServiceOption) int { return strings.Compare(a.Name, b.Name) })
	description, err := b.description()
	if err != nil {
		return err
	}
	entity.Description = description
	b.pkg.Entity = entity
	return nil
}

func (b *builder) capabilityMethod(c capability) Method {
	param := Param{Name: paramName(c.name), Type: c.valueType}
	publish := Publish{TopicKey: c.command.topic.key, Payload: Payload{Param: param.Name, Value: c.value}}
	if c.command.template != nil {
		publish.TemplateKey = c.command.template.key
	}
	method := Method{
		Name:      "Set" + c.name,
		Params:    []Param{param},
		Command:   snakeCase(c.name),
		Publishes: []Publish{publish},
	}
	if c.service != nil {
		method.Service = c.service.name
		method.Data = []DataEntry{{Key: c.service.key, Param: param.Name}}
	}
	method.Doc = b.methodDoc(method)
	return method
}

func (b *builder) setterMethod(setter curate.Setter) Method {
	method := Method{Name: "Set" + setter.Name, Command: snakeCase(setter.Name), Service: setter.Service}
	for _, p := range setter.Params {
		method.Params = append(method.Params, Param{Name: p.Name, Type: curate.Float})
		method.Data = append(method.Data, DataEntry{Key: p.Key, Param: p.Name})
		method.Publishes = append(method.Publishes, Publish{
			Name:     p.Key,
			TopicKey: b.config[p.CommandTopic].key,
			Payload:  Payload{Param: p.Name, Value: ValueNumber},
		})
	}
	method.Doc = b.methodDoc(method)
	return method
}

func (b *builder) actionMethod(a action) Method {
	method := Method{Name: a.name, Command: snakeCase(a.name), Service: a.service, Options: a.options}
	if a.mqtt != nil {
		publish := Publish{TopicKey: a.mqtt.topic.key, Payload: Payload{Literal: a.mqtt.payload.Default}}
		if a.mqtt.template != nil {
			publish.TemplateKey = a.mqtt.template.key
		}
		publish.PayloadKey = a.mqtt.payload.Key
		method.Publishes = []Publish{publish}
	}
	method.Doc = b.methodDoc(method)
	return method
}

// methodDoc says what a method does: core's description of its service, then
// what it does on each transport.
func (b *builder) methodDoc(m Method) string {
	published := []string{}
	fixed := ""
	for _, p := range m.Publishes {
		published = append(published, p.TopicKey)
		switch {
		case p.PayloadKey != "":
			fixed = p.PayloadKey
		case p.Payload.Param == "":
			fixed = fmt.Sprintf("%q", p.Payload.Literal)
		}
	}
	over := "publishes to " + listOf(published)
	if fixed != "" {
		over = "publishes " + fixed + " to " + listOf(published)
	}
	service := "calls " + b.kind + "." + m.Service
	var wire string
	switch {
	case m.Service == "":
		return fmt.Sprintf("%s %s. Home Assistant has no service for it.", m.Name, over)
	case len(published) == 0:
		wire = fmt.Sprintf("%s %s. It has no MQTT equivalent.", m.Name, service)
	default:
		wire = fmt.Sprintf("%s %s, or %s.", m.Name, service, over)
	}
	if text := b.domain.ServiceDescriptions[m.Service]; text != "" {
		wire += " Core describes the service: " + strings.TrimSuffix(text, ".") + "."
	}
	return wire
}

// description declares how an MQTT transport assembles the state: the config
// options copied into the attributes and the state topics to watch.
func (b *builder) description() (Description, error) {
	description := Description{}
	if _, ok := b.config["value_template"]; ok {
		description.ValueTemplate = true
	}
	for _, c := range b.derived.capabilities {
		if c.report == nil {
			continue
		}
		topic := StateTopic{TopicKey: c.report.topic.key}
		if c.report.template != nil {
			topic.TemplateKey = c.report.template.key
		}
		decoder, err := b.decoder(c)
		if err != nil {
			return description, err
		}
		topic.Decoder = decoder
		description.Topics = append(description.Topics, topic)
	}
	seeds, err := b.seeds()
	description.Seeds = seeds
	return description, err
}

// decoder picks how a capability's state payload enters the snapshot.
func (b *builder) decoder(c capability) (*Decoder, error) {
	if c.entity != nil {
		switch c.entity.kind {
		case stateEnum:
			return &Decoder{Kind: DecodeEnumState}, nil
		case stateLower:
			return &Decoder{Kind: DecodeLowerState}, nil
		case statePower:
			return &Decoder{Kind: DecodePowerState, Power: &PowerPayloads{
				On: c.entity.power.on, Off: c.entity.power.off,
			}}, nil
		}
		return &Decoder{Kind: DecodeRawState}, nil
	}
	if c.property == nil {
		return nil, nil
	}
	kind, err := attributeDecoder(c)
	if err != nil {
		return nil, err
	}
	return &Decoder{Kind: kind, Attribute: c.property.wire}, nil
}

func attributeDecoder(c capability) (DecoderKind, error) {
	t := c.property.field.Type
	if !t.Slice && !t.Map {
		switch {
		case t.Name == "float64" && t.Optional:
			return DecodeNumber, nil
		case t.Name == "int" && t.Optional:
			return DecodeInteger, nil
		case t.Name == "float64":
			return DecodeRequiredNumber, nil
		case t.Name == "int":
			return DecodeRequiredInteger, nil
		case t.Name == "string" && t.Optional:
			return DecodeText, nil
		case t.Name == "string":
			return DecodeRequiredText, nil
		case t.Optional && c.value == ValueEnum:
			return DecodeText, nil
		case c.value == ValueEnum:
			return DecodeRequiredText, nil
		}
	}
	return 0, fmt.Errorf("capability %s: no decoder writes the attribute type %s", c.name, t)
}

// seeds are the options that are static attributes: those the platform copies
// into an attribute, the option lists of the capabilities, and the options
// named like an attribute of the same type.
func (b *builder) seeds() ([]Seed, error) {
	if b.domain.MQTT == nil {
		return nil, nil
	}
	claimed := b.stateTopicFields()
	listed := map[string]string{}
	for _, c := range b.derived.capabilities {
		if c.options != nil {
			listed[c.options.key] = snakeCase(c.name) + "s"
		}
	}
	seeds := []Seed{}
	seeded := map[string]bool{}
	for _, key := range b.configOrder {
		config := b.config[key]
		if claimed[key] || strings.HasSuffix(config.option.Type, "-topic") || config.option.Type == "template" ||
			strings.HasSuffix(key, "_payload") || strings.HasPrefix(key, "payload_") {
			continue
		}
		candidates := []*attribute{}
		if copied, ok := b.domain.MQTT.Wiring.Seeds[key]; ok {
			copied = strings.TrimPrefix(copied, "native_")
			candidates = append(candidates, b.attributes.by(func(a attribute) bool { return a.property == copied }))
		}
		if plural, ok := listed[key]; ok {
			candidates = append(candidates, b.attributes.by(func(a attribute) bool { return a.property == plural }))
		}
		candidates = append(candidates, b.attributes.by(func(a attribute) bool { return a.wire == key }))
		for _, a := range candidates {
			if a != nil && !seeded[a.wire] && holds(a.field.Type, config.typ) {
				kind, ok := seedType(a.field.Type)
				if !ok {
					return nil, fmt.Errorf("the option %s seeds %s, whose type %s has no coercion", key, a.wire, a.field.Type)
				}
				seeds = append(seeds, Seed{ConfigKey: key, Attribute: a.wire, Type: kind})
				seeded[a.wire] = true
				break
			}
		}
	}
	return seeds, nil
}

// seedType is how the runtime coerces an option into an attribute of type t.
func seedType(t curate.Type) (SeedType, bool) {
	enum := t.Package == "" && !t.IsBuiltin()
	switch {
	case t.Map:
		return "", false
	case t.Slice && t.Name == "int":
		return SeedIntegerList, true
	case t.Slice:
		return SeedTextList, enum || t.Name == "string"
	case t.Name == "int":
		return SeedInteger, true
	case scalar(t) == "number":
		return SeedNumber, true
	case scalar(t) == "bool":
		return SeedBool, true
	}
	return SeedText, enum || scalar(t) == "string"
}

// holds says an attribute of type a can be filled from an option of type o.
func holds(a, o curate.Type) bool {
	switch {
	case a.Slice && o.Slice:
		return true
	case a.Slice || o.Slice || a.Map || o.Map:
		return false
	case a.Package == "" && !a.IsBuiltin() && o.Package == "" && o.Name == "string":
		return true
	case scalar(a) != "":
		return scalar(a) == scalar(o)
	}
	return a.Name == o.Name && a.Package == o.Package
}

// stateTopicFields are the options the capabilities use as topics.
func (b *builder) stateTopicFields() map[string]bool {
	fields := map[string]bool{}
	for _, c := range b.derived.capabilities {
		for _, option := range []*topicOption{c.command, c.report} {
			if option != nil {
				fields[option.topic.key] = true
			}
		}
	}
	return fields
}

// scalar classifies the types a config option can seed an attribute with.
func scalar(t curate.Type) string {
	if t.Slice || t.Map || t.Package != "" {
		return ""
	}
	switch t.Name {
	case "float64", "int":
		return "number"
	case "string":
		return "string"
	case "bool":
		return "bool"
	}
	return ""
}

// packageDoc describes what the package owns.
func (b *builder) packageDoc() []string {
	article := "Package " + b.pkg.Name + " is Home Assistant's " + b.kind + " domain: "
	owns := []string{"its types"}
	if b.pkg.Config != nil {
		owns = append(owns, "its MQTT discovery config")
	}
	doc := []string{article + listOf(owns) + "."}
	if b.pkg.Entity != nil {
		over := "over HTTP"
		if b.pkg.Config != nil {
			over = "over HTTP or MQTT"
		}
		doc = append(doc, "", "Entity controls one "+b.kind+" entity "+over+".")
	}
	if len(b.curation.Notes) > 0 {
		doc = append(doc, "")
		doc = append(doc, b.curation.Notes...)
	}
	for _, note := range b.derived.notes {
		doc = append(doc, "", note)
	}
	if len(b.pkg.Links) > 0 {
		doc = append(doc, "", "Home Assistant documents the domain here:")
		for _, link := range b.pkg.Links {
			doc = append(doc, "", link.Title+": "+link.URL)
		}
	}
	return doc
}
