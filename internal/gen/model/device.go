package model

import (
	"fmt"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
)

// buildDevice derives the served entity of an entity domain with an MQTT
// integration.
func (b *builder) buildDevice() error {
	switch {
	case b.pkg.Config == nil && b.curation.NoDevice != "":
		return fmt.Errorf("NoDevice is set, but the domain has no MQTT integration")
	case b.pkg.Config == nil:
		return nil
	case b.pkg.Entity == nil && b.curation.NoDevice == "":
		return fmt.Errorf("the domain has an MQTT integration but no entity to serve: set NoDevice to the reason")
	case b.curation.NoDevice != "":
		return nil
	}
	d := &Device{}
	steps := []func(*Device) error{
		b.deviceIdentity,
		b.deviceOptions,
		b.deviceCallbacks,
		b.deviceDefaults,
		b.deviceReports,
	}
	for _, step := range steps {
		if err := step(d); err != nil {
			return err
		}
	}
	b.pkg.Device = d
	b.pkg.Doc = slices.Insert(b.pkg.Doc, 3, "Device serves one over MQTT.")
	return nil
}

// deviceIdentity checks the config fields every device sets, and finds the
// availability fields.
func (b *builder) deviceIdentity(d *Device) error {
	for _, name := range []string{"name", "unique_id"} {
		field, ok := b.allConfig[name]
		if !ok || field.typ != curate.String.Opt() {
			return fmt.Errorf("a device needs the optional string config field %s", name)
		}
	}
	if details, ok := b.allConfig["device"]; ok {
		if details.typ != curate.Shared("MQTTDeviceDetails").Opt() {
			return fmt.Errorf("the config field Device is %s", details.typ)
		}
		d.DeviceDetails = true
	}
	availability, err := b.config.require("the device", "availability_topic")
	if err != nil {
		return err
	}
	d.Availability = availability.ref()
	available, hasAvailable := b.config["payload_available"]
	notAvailable, hasNotAvailable := b.config["payload_not_available"]
	if hasAvailable && hasNotAvailable {
		on, off := available.ref(), notAvailable.ref()
		d.PayloadAvailable, d.PayloadNotAvailable = &on, &off
	}
	_, d.ExpireAfter = b.config["expire_after"]
	return nil
}

func (b *builder) deviceOptions(d *Device) error {
	for _, c := range b.derived.capabilities {
		if c.options == nil {
			continue
		}
		if c.value != ValueEnum && c.value != ValueText {
			return fmt.Errorf("capability %s lists options but is neither an enum nor text", c.name)
		}
		doc := fmt.Sprintf("With%ss declares the supported %s options", c.name, snakeCase(c.name))
		if c.entity == nil && !c.unserved {
			doc += " and enables their topics"
		}
		param := "values"
		if strings.HasSuffix(c.name, "Mode") {
			param = "modes"
		}
		d.Options = append(d.Options, Option{
			Name: "With" + c.name + "s", Doc: doc + ".", Strings: true,
			Params: []Param{{Name: param, Type: c.valueType}},
			Fields: []ConfigRef{c.options.ref()},
		})
	}
	for _, curated := range b.curation.DeviceOptions {
		option := Option{Name: "With" + curated.Name}
		keys := []string{}
		for _, name := range curated.Options {
			field, err := b.config.require("device option "+curated.Name, name)
			if err != nil {
				return err
			}
			if field.typ != curate.Float.Opt() {
				return fmt.Errorf("device option %s: %s is %s, not an optional number", curated.Name, name, field.typ)
			}
			keys = append(keys, field.key)
			option.Params = append(option.Params, Param{Name: optionParam(field.goName), Type: curate.Float})
			option.Fields = append(option.Fields, field.ref())
		}
		option.Doc = fmt.Sprintf("%s sets %s.", option.Name, listOf(keys))
		d.Options = append(d.Options, option)
	}
	return nil
}

// optionParam names a device option parameter after its config field:
// MinTemp is min.
func optionParam(field string) string {
	for _, bound := range []string{"Min", "Max"} {
		if strings.HasPrefix(field, bound) {
			return strings.ToLower(bound)
		}
	}
	return lowerFirstWord(field)
}

// onPowerTopic are the actions on the power topic.
func (in interactions) onPowerTopic() []action {
	return filter(in.actions, func(a action) bool { return a.mqtt != nil && a.mqtt.power })
}

// triggers are the other actions with an MQTT command.
func (in interactions) triggers() []action {
	return filter(in.actions, func(a action) bool { return a.mqtt != nil && !a.mqtt.power })
}

func filter[T any](values []T, keep func(T) bool) []T {
	kept := []T{}
	for _, v := range values {
		if keep(v) {
			kept = append(kept, v)
		}
	}
	return kept
}

// deviceCallbacks declares the command topics served: the capabilities, power
// and the other actions.
func (b *builder) deviceCallbacks(d *Device) error {
	for _, c := range b.derived.capabilities {
		if c.command == nil || c.unserved {
			continue
		}
		if c.value == ValueBool {
			return fmt.Errorf("capability %s: a bool command has no payload parser", c.name)
		}
		method := "On" + c.name + "Command"
		d.Callbacks = append(d.Callbacks, Callback{
			Method: method, Member: "on" + c.name,
			Doc:   fmt.Sprintf("%s registers the callback for Home Assistant requesting a change of %s.", method, snakeCase(c.name)),
			Value: &Param{Name: paramName(c.name), Type: c.valueType},
			Topic: c.command.topic.ref(), Parse: c.value,
		})
	}
	if power := b.derived.power; power != nil && len(b.derived.onPowerTopic()) > 0 {
		d.Callbacks = append(d.Callbacks, Callback{
			Method: "OnPowerCommand", Member: "onPower",
			Doc:   "OnPowerCommand registers the callback for Home Assistant turning the device on or off.",
			Value: &Param{Name: "on", Type: curate.Bool},
			Topic: power.topic.ref(), Parse: ValueBool, On: power.on, Off: power.off,
		})
	}
	for _, a := range b.derived.triggers() {
		method := "On" + a.name + "Command"
		d.Callbacks = append(d.Callbacks, Callback{
			Method: method, Member: "on" + a.name,
			Doc:   fmt.Sprintf("%s registers the callback for Home Assistant requesting %s.", method, a.service),
			Topic: a.mqtt.topic.ref(), On: a.mqtt.payload,
		})
	}
	return nil
}

// deviceDefaults orders the default topics. The first default of a field wins,
// so later ones of a field already always defaulted are dropped.
func (b *builder) deviceDefaults(d *Device) error {
	always := map[string]bool{}
	add := func(gates, unless []ConfigRef, topics ...DefaultTopic) {
		topics = filter(topics, func(t DefaultTopic) bool { return !always[t.Field.Field] })
		if len(topics) == 0 {
			return
		}
		if len(gates) == 0 && len(unless) == 0 {
			for _, t := range topics {
				always[t.Field.Field] = true
			}
			// Unconditional neighbours read best as one block.
			if n := len(d.Defaults); n > 0 && len(d.Defaults[n-1].Gates) == 0 && len(d.Defaults[n-1].Unless) == 0 {
				d.Defaults[n-1].Topics = append(d.Defaults[n-1].Topics, topics...)
				return
			}
		}
		d.Defaults = append(d.Defaults, DefaultGroup{Gates: gates, Unless: unless, Topics: topics})
	}
	of := func(field configField, suffix string) DefaultTopic {
		return DefaultTopic{Field: field.ref(), Suffix: suffix}
	}
	for _, c := range b.derived.capabilities {
		if c.unserved {
			continue
		}
		gates := []ConfigRef{}
		for _, gate := range c.gates {
			if !nilable(gate.typ) {
				return fmt.Errorf("capability %s is gated on %s, which cannot be unset", c.name, gate.goName)
			}
			gates = append(gates, gate.ref())
		}
		topics := []DefaultTopic{}
		if c.command != nil {
			topics = append(topics, of(c.command.topic, topicSuffix(c.command.topic.goName, "set")))
		}
		if c.report != nil {
			topics = append(topics, of(c.report.topic, topicSuffix(c.report.topic.goName, "state")))
		}
		add(gates, nil, topics...)
	}
	for _, a := range b.derived.triggers() {
		add(nil, nil, of(a.mqtt.topic, snakeCase(a.name)+"/set"))
	}
	if actions := b.derived.onPowerTopic(); len(actions) > 0 {
		topic := actions[0].mqtt.topic
		add(nil, nil, of(topic, topicSuffix(topic.goName, "set")))
	}
	if err := b.curatedDefaults(add); err != nil {
		return err
	}
	b.requiredDefaults(d, add)
	availability := b.config["availability_topic"]
	add(nil, nil, of(availability, "availability"))
	return nil
}

func (b *builder) curatedDefaults(add func(gates, unless []ConfigRef, topics ...DefaultTopic)) error {
	for _, curated := range b.curation.DefaultTopics {
		// A default may name an ignored topic.
		field, ok := b.allConfig[curated.Option]
		if !ok {
			return fmt.Errorf("DefaultTopics refers to the unknown option %s", curated.Option)
		}
		unless := []ConfigRef{}
		for _, name := range curated.UnlessSet {
			other, ok := b.allConfig[name]
			if !ok {
				return fmt.Errorf("DefaultTopics %s refers to the unknown option %s", curated.Option, name)
			}
			unless = append(unless, other.ref())
		}
		add(nil, unless, DefaultTopic{Field: field.ref(), Suffix: curated.Suffix})
	}
	return nil
}

// requiredDefaults defaults the topics core rejects a config without and
// nothing else has defaulted.
func (b *builder) requiredDefaults(d *Device, add func(gates, unless []ConfigRef, topics ...DefaultTopic)) {
	defaulted := map[string]bool{}
	for _, group := range d.Defaults {
		for _, t := range group.Topics {
			defaulted[t.Field.Field] = true
		}
	}
	for _, key := range sortedKeys(b.allConfig) {
		field := b.allConfig[key]
		if !field.option.Required || !strings.HasSuffix(field.option.Type, "-topic") || defaulted[field.goName] {
			continue
		}
		leaf := "state"
		if field.option.Type == "publish-topic" {
			leaf = "set"
		}
		add(nil, nil, DefaultTopic{Field: field.ref(), Suffix: topicSuffix(field.goName, leaf)})
	}
}

// nilable says a config field of this type is unset when nil.
func nilable(t curate.Type) bool { return t.Optional || t.Slice || t.Map }

// deviceReports declares the Report methods, one per state topic served.
func (b *builder) deviceReports(d *Device) error {
	for _, c := range b.derived.capabilities {
		if c.report == nil || c.unserved {
			continue
		}
		name := c.reportName()
		report := Report{
			Method: "Report" + name, Name: snakeCase(name), Topic: c.report.topic.ref(), Value: c.value,
			Param: Param{Name: paramName(c.name), Type: c.valueType},
		}
		what := "the " + snakeCase(name)
		if c.entity != nil && c.entity.kind == statePower {
			what = "the entity as on or off"
			report.Param = Param{Name: "on", Type: curate.Bool}
			report.On, report.Off = c.entity.power.on, c.entity.power.off
		} else if c.value == ValueBool {
			return fmt.Errorf("capability %s: a bool report has no payload", c.name)
		}
		report.Doc = []string{
			fmt.Sprintf("%s reports %s on %s. opts override the client's state QoS and retain defaults for this publish.",
				report.Method, what, c.report.topic.key),
		}
		if d.ExpireAfter {
			report.Doc = append(report.Doc,
				"With ExpireAfter configured pass mqtt.StateRetained(false), or Home Assistant restores a retained value after the entity has expired.")
		}
		d.Reports = append(d.Reports, report)
		d.StateTopics = append(d.StateTopics, c.report.topic.ref())
	}
	return nil
}
