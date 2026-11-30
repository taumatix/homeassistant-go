package model

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
)

// entityStateName is the capability of a state topic which only carries the
// entity state.
const entityStateName = "State"

// untypedBoolReason is why a command topic carrying a boolean gets no method.
const untypedBoolReason = "a boolean over payloads the config chooses, which no setter can pick between"

// capability is one settable or observable aspect of a domain. Every part but
// the name and type may be absent.
type capability struct {
	name      string
	valueType curate.Type
	value     ValueKind

	// command sets it over MQTT; nil for a capability which is only reported.
	command *topicOption
	// service sets it over HTTP; only a capability with a command has one.
	service *serviceParam
	// report is the topic reporting it.
	report *topicOption
	// entity says that report carries the entity state, and how it is written.
	// With nil, report carries property.
	entity *stateEncoding
	// property is the attribute holding the value.
	property *attribute
	// options is the option listing the supported values.
	options *configField

	// unserved gives it no default topic, callback or report on a device.
	unserved bool
	// gates enable its default topics when one of them is set.
	gates []configField
}

// topicOption is the option naming a topic, with its template option.
type topicOption struct {
	topic    configField
	template *configField
}

// serviceParam is the service data field a setter sends its value in.
type serviceParam struct{ name, key string }

// stateKind says how a topic writes the entity state.
type stateKind int

const (
	stateEnum stateKind = iota
	stateRaw
	stateLower
	statePower
)

type stateEncoding struct {
	kind stateKind
	// power is set for statePower.
	power *powerState
}

// powerState is what a state topic says when the entity is on or off.
type powerState struct{ on, off Setting }

// reportName names the device's Report method: after the attribute when there
// is one (Temperature reports as ReportTargetTemperature).
func (c capability) reportName() string {
	if c.property != nil {
		return c.property.field.Name
	}
	return c.name
}

// asUndecodedText keeps only the report of a boolean carried by configurable on
// and off payloads (fan oscillation): its state topic is read as text, without
// being decoded into an attribute.
func (c capability) asUndecodedText() capability {
	c.command, c.property = nil, nil
	c.valueType, c.value = curate.String, ValueText
	return c
}

// capabilitySet is what a step deriving capabilities returns.
type capabilitySet struct {
	capabilities []capability
	// dropped are the command topics left without a method, with the reason.
	dropped map[string]string
}

func (s capabilitySet) plus(other capabilitySet) capabilitySet {
	dropped := map[string]string{}
	maps.Copy(dropped, s.dropped)
	maps.Copy(dropped, other.dropped)
	return capabilitySet{capabilities: slices.Concat(s.capabilities, other.capabilities), dropped: dropped}
}

// topics are those the set has taken.
func (s capabilitySet) topics() []string {
	taken := sortedKeys(s.dropped)
	for _, c := range s.capabilities {
		for _, option := range []*topicOption{c.command, c.report} {
			if option != nil {
				taken = append(taken, option.topic.key)
			}
		}
	}
	return taken
}

// services are those a capability of the set sets.
func (s capabilitySet) services() []string {
	services := []string{}
	for _, c := range s.capabilities {
		if c.service != nil {
			services = append(services, c.service.name)
		}
	}
	return services
}

// reservations are the topics decided before any rule runs.
type reservations struct {
	// setters, runtime and skipped map a topic option to the curated setter
	// publishing to it, to what the runtime does with it, and to why it is
	// left out.
	setters, runtime, skipped map[string]string
}

func (r reservations) topics() topicSet {
	return topicSet{}.with(slices.Concat(sortedKeys(r.setters), sortedKeys(r.runtime), sortedKeys(r.skipped))...)
}

// reserveTopics sets aside the topics of the runtime and those the curation
// gives to its multi-parameter setters.
func reserveTopics(src source) (reservations, error) {
	r := reservations{setters: map[string]string{}, runtime: map[string]string{}, skipped: map[string]string{}}
	if _, ok := src.config["availability_topic"]; ok {
		r.runtime["availability_topic"] = "a served device reports its availability there"
	}
	if _, ok := src.config["json_attributes_topic"]; ok {
		r.skipped["json_attributes_topic"] = "extra attributes in a JSON document, which is not offered yet"
	}
	failures := []error{}
	for _, setter := range src.curation.Setters {
		description, ok := src.services[setter.Service]
		if !ok {
			failures = append(failures, errorf("setter %s refers to the unknown service %s", setter.Name, setter.Service))
			continue
		}
		for _, param := range setter.Params {
			_, err := src.config.require("setter "+setter.Name, param.CommandTopic)
			failures = append(failures, err)
			if _, ok := description.FlatFields()[param.Key]; !ok {
				failures = append(failures, errorf("service %s has no field %s", setter.Service, param.Key))
			}
			r.setters[param.CommandTopic] = "Set" + setter.Name
		}
	}
	for _, key := range src.curation.ReplacedTopics {
		if _, err := src.config.require("ReplacedTopics", key); err != nil {
			failures = append(failures, err)
		}
		if _, published := r.setters[key]; !published {
			r.skipped[key] = "replaced by a curated setter"
		}
		// What a replaced command topic sets is reported through the setter's
		// service, so its state topic goes too.
		if prefix, ok := strings.CutSuffix(key, "_command_topic"); ok {
			if state := prefix + "_state_topic"; src.isState(state) {
				r.skipped[state] = "it reports a value only a setter with several parameters sets, which is not decoded yet"
			}
		}
	}
	return r, errors.Join(failures...)
}

// commandDraft is a command topic about to become a capability.
type commandDraft struct {
	name, topic string
	// service sets the value, nil for a topic no service uses.
	service *serviceParam
	// shared says the topic also carries payload actions, so a device cannot
	// tell a value from them.
	shared bool
}

// fromCommand gives a command topic its state topic, attribute, type and
// options. taken are the topics no state may come from.
func (src source) fromCommand(draft commandDraft, taken topicSet) (capabilitySet, error) {
	c := capability{name: draft.name, service: draft.service}
	c.command = &topicOption{
		topic:    src.config[draft.topic],
		template: src.config.optional(strings.TrimSuffix(draft.topic, "_topic") + "_template"),
	}
	state := ""
	if !draft.shared {
		state = src.pairedState(draft.topic, taken)
	}
	if state != "" && state == src.entityTopic {
		c = src.asEntityState(c)
	} else {
		name := snakeCase(c.name)
		if state != "" {
			c.property = src.topicAttribute(state, name)
		}
		if c.property == nil {
			c.property = src.namedAttribute(name, nil)
		}
		if state == "" && !draft.shared && c.property != nil {
			state = src.stateTopicOf(c.property.property, taken)
		}
		if state != "" && c.property == nil && len(src.attributes) > 0 {
			return capabilitySet{}, errorf("capability %s: core does not say which attribute %s reports: ignore the topic with a reason", c.name, state)
		}
		c.valueType, c.value = src.valueOf(c)
	}
	if state != "" {
		c.report = src.reportOn(state)
	}
	c.options = src.optionList(c.name, topicPrefix(draft.topic))

	set := capabilitySet{}
	if c.value == ValueBool {
		if c.service != nil {
			return set, errorf("%s.%s: %s carries %s: add SkipServices with the reason",
				src.kind, c.service.name, draft.topic, untypedBoolReason)
		}
		c = c.asUndecodedText()
		set.dropped = map[string]string{draft.topic: untypedBoolReason}
	}
	if c.command == nil && c.report == nil {
		return set, nil
	}
	c, err := src.forDevice(c, draft.shared)
	set.capabilities = []capability{c}
	return set, err
}

// reportOn is the state topic option key with its template.
func (src source) reportOn(key string) *topicOption {
	return &topicOption{topic: src.config[key], template: src.stateTemplate(key)}
}

// forDevice decides how a device serves a capability. shared says its command
// topic also carries payload actions.
func (src source) forDevice(c capability, shared bool) (capability, error) {
	c.unserved = shared || listed(src.used, "DeviceSkip", src.curation.DeviceSkip, c.name)
	// Optional features are served only when the device declares their
	// options; the entity state is always served.
	if c.options != nil && c.entity == nil {
		c.gates = []configField{*c.options}
	}
	curated, ok := lookup(src.used, "DeviceGates", src.curation.DeviceGates, c.name)
	if !ok {
		return c, nil
	}
	c.gates = nil
	for _, name := range curated {
		field, err := src.config.require("DeviceGates "+c.name, name)
		if err != nil {
			return c, err
		}
		c.gates = append(c.gates, field)
	}
	return c, nil
}

// optionList is the option listing the values a capability supports: the
// plural of its topic's name or of its own.
func (src source) optionList(name, prefix string) *configField {
	for _, candidate := range []string{prefix + "s", snakeCase(name) + "s"} {
		if options := src.config.optional(candidate); options != nil && options.typ == curate.String.List() {
			return options
		}
	}
	return nil
}

// valueOf types a capability: the enum named after it or after its attribute,
// else the attribute's number or bool, else what the service takes.
func (src source) valueOf(c capability) (curate.Type, ValueKind) {
	candidates := []string{c.name}
	if c.property != nil {
		candidates = append(candidates, c.property.field.Name)
	}
	for _, candidate := range candidates {
		if slices.ContainsFunc(src.enums, func(e Enum) bool { return e.Name == candidate && !e.Flags }) {
			return curate.Local(candidate), ValueEnum
		}
	}
	if c.property != nil && !c.property.field.Type.Slice && !c.property.field.Type.Map {
		switch c.property.field.Type.Name {
		case "float64", "int":
			return curate.Float, ValueNumber
		case "bool":
			return curate.Bool, ValueBool
		}
		return curate.String, ValueText
	}
	if c.service != nil && src.services[c.service.name].FlatFields()[c.service.key].SelectorKind() == "number" {
		return curate.Float, ValueNumber
	}
	return curate.String, ValueText
}

// asEntityState types a capability whose topic carries the entity state, and
// says how the topic writes it.
func (src source) asEntityState(c capability) capability {
	enum := src.enumNames[src.domain.Entity.State.Enum]
	if enum == c.name {
		c.valueType, c.value = curate.Local(enum), ValueEnum
		c.entity = &stateEncoding{kind: stateEnum}
		return c
	}
	c.entity = &stateEncoding{kind: src.verbatimState()}
	c.valueType, c.value = src.valueOf(c)
	// A state core types as a number is one on the wire too (number).
	if kind := src.domain.Entity.State.Type; c.value == ValueText && (kind == "float" || kind == "int") {
		c.valueType, c.value = curate.Float, ValueNumber
	}
	return c
}

// verbatimState is how a topic writes a state which is neither an enum's value
// nor on and off.
func (src source) verbatimState() stateKind {
	if src.lowercaseState() {
		return stateLower
	}
	return stateRaw
}

// setterCapabilities makes a capability of every setting service with a
// command topic. A topic of the shared actions is shared with them; any other
// taken one is not available.
func setterCapabilities(src source, offered []string, shared actionBindings, taken topicSet) (capabilitySet, error) {
	set := capabilitySet{}
	for _, service := range offered {
		sets, ok := setterName(service)
		if !ok {
			continue
		}
		key, ok := src.valueField(service, sets)
		topic := src.setterTopic(service, sets)
		if !ok || topic == "" {
			continue
		}
		isShared := slices.Contains(shared.topics(), topic)
		if taken[topic] && !isShared {
			continue
		}
		made, err := src.fromCommand(commandDraft{
			name:    camelCase(strings.TrimPrefix(sets, src.kind+"_")),
			topic:   topic,
			service: &serviceParam{name: service, key: key},
			shared:  isShared,
		}, taken.with(topic))
		if err != nil {
			return set, err
		}
		set = set.plus(made)
		taken = taken.with(topic).with(made.topics()...)
	}
	return set, nil
}

// commandCapabilities makes a capability, with no service, of every command
// topic nothing else uses.
func commandCapabilities(src source, taken topicSet) (capabilitySet, error) {
	set := capabilitySet{}
	failures := []error{}
	for _, key := range src.order {
		if !src.isCommand(key) || taken[key] {
			continue
		}
		prefix := topicPrefix(key)
		if prefix == "" {
			failures = append(failures, errorf("%s has no use core or the services name: ignore it with a reason", key))
			continue
		}
		made, err := src.fromCommand(commandDraft{name: camelCase(prefix), topic: key}, taken.with(key))
		failures = append(failures, err)
		set = set.plus(made)
		taken = taken.with(key).with(made.topics()...)
	}
	return set, errors.Join(failures...)
}

// entityStateCapability reads the entity state from its topic when no
// command's capability does: as on and off where the state is that and the
// platform has the payloads, else as it is.
func entityStateCapability(src source, taken topicSet) (capabilitySet, error) {
	key := src.entityTopic
	if key == "" || taken[key] {
		return capabilitySet{}, nil
	}
	c := capability{name: entityStateName, report: src.reportOn(key)}
	on, off := src.powerStateOption("on"), src.powerStateOption("off")
	if src.domain.Entity.State.OnOff && on != nil && off != nil {
		onPayload, errOn := src.powerStateSetting(*on)
		offPayload, errOff := src.powerStateSetting(*off)
		if err := errors.Join(errOn, errOff); err != nil {
			return capabilitySet{}, err
		}
		c.valueType, c.value = curate.Bool, ValueBool
		c.entity = &stateEncoding{kind: statePower, power: &powerState{on: onPayload, off: offPayload}}
	} else {
		c.valueType, c.value = curate.String, ValueText
		c.entity = &stateEncoding{kind: src.verbatimState()}
	}
	c, err := src.forDevice(c, false)
	return capabilitySet{capabilities: []capability{c}}, err
}

// powerStateOption is the option naming what the state topic says when on or
// off: state_on, else payload_on.
func (src source) powerStateOption(which string) *configField {
	if option := src.config.optional("state_" + which); option != nil {
		return option
	}
	return src.config.optional("payload_" + which)
}

// powerStateSetting is what a state topic says: like payloadSetting, but
// through the options core's platform falls back to (state_on, else
// payload_on). A default curated for the command is the state's too.
func (src source) powerStateSetting(option configField) (Setting, error) {
	fallbacks := src.fallbacksOf(option)
	setting, err := src.payloadSetting(option, fallbacks...)
	for _, other := range fallbacks {
		if other.typ != curate.String.Opt() {
			return setting, errorf("%s falls back to %s, which is %s, not an optional string", option.key, other.key, other.typ)
		}
		setting.Fallbacks = append(setting.Fallbacks, SettingOption{Ref: other.ref(), Key: other.key})
	}
	return setting, err
}

// fallbacksOf are the options the platform reads, in turn, where option is
// unset or empty.
func (src source) fallbacksOf(option configField) []configField {
	chain := []configField{}
	seen := map[string]bool{option.key: true}
	for key := option.key; ; {
		next, ok := src.domain.MQTT.Wiring.Fallbacks[key]
		other := src.config.optional(next)
		if !ok || seen[next] || other == nil {
			return chain
		}
		chain = append(chain, *other)
		seen[next], key = true, next
	}
}

// reportCapabilities makes a read-only capability of every other state topic.
func reportCapabilities(src source, taken topicSet) (capabilitySet, error) {
	set := capabilitySet{}
	failures := []error{}
	for _, key := range src.order {
		if !src.isState(key) || taken[key] {
			continue
		}
		prefix := topicPrefix(key)
		c := capability{name: camelCase(prefix)}
		if c.property = src.topicAttribute(key, prefix); c.property == nil {
			c.property = src.namedAttribute(prefix, nil)
		}
		if c.property == nil {
			failures = append(failures, errorf("%s: core does not say which attribute it reports: ignore it with a reason", key))
			continue
		}
		c.report = src.reportOn(key)
		if c.valueType, c.value = src.valueOf(c); c.value == ValueBool {
			c = c.asUndecodedText()
		}
		c.options = src.optionList(c.name, prefix)
		c, err := src.forDevice(c, false)
		failures = append(failures, err)
		set.capabilities = append(set.capabilities, c)
		taken = taken.with(key)
	}
	return set, errors.Join(failures...)
}

// inServedOrder returns the capabilities in the order the generated code
// serves them: those with a command topic, the other topics, then the entity
// state.
func inServedOrder(capabilities []capability) []capability {
	rank := func(c capability) (int, string) {
		switch {
		case c.command != nil:
			return 0, c.command.topic.key
		case c.name == entityStateName:
			return 2, ""
		}
		return 1, c.report.topic.key
	}
	return slices.SortedStableFunc(slices.Values(capabilities), func(a, b capability) int {
		rankA, keyA := rank(a)
		rankB, keyB := rank(b)
		if rankA != rankB {
			return rankA - rankB
		}
		return strings.Compare(keyA, keyB)
	})
}
