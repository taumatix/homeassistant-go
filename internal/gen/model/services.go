package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// errorf is fmt.Errorf, for the many one-line refusals of this package.
var errorf = fmt.Errorf

// action is a service without a capability of its own: a method named after
// it, with an optional MQTT command.
type action struct {
	name    string
	service string
	options bool
	// mqtt is nil when the action does not exist over MQTT.
	mqtt *actionTopic
}

// actionTopic is the MQTT side of an action.
type actionTopic struct {
	topic    configField
	template *configField
	payload  Setting
	// power says it is turn_on or turn_off on the power topic.
	power bool
}

// actionBindings are the MQTT sides of actions, by service.
type actionBindings map[string]*actionTopic

// topics are those the bindings publish to.
func (b actionBindings) topics() []string {
	topics := []string{}
	for _, service := range sortedKeys(b) {
		topics = append(topics, b[service].topic.key)
	}
	return topics
}

// powerTopic is the on/off command topic with its two payloads.
type powerTopic struct {
	topic   configField
	on, off Setting
}

// omissions are the services which get no method.
type omissions struct {
	// reasons says why, by service.
	reasons map[string]string
	// notes tell the package's users how to call them.
	notes []string
}

// omitServices finds the curated skips, and the services a method cannot offer:
// those which only answer with data, which a Command cannot carry, and those
// which target no entity.
func omitServices(src source) (omissions, error) {
	omitted := omissions{reasons: map[string]string{}}
	failures := []error{}
	for _, service := range sortedKeys(src.curation.SkipServices) {
		if _, ok := src.services[service]; !ok {
			continue // reported as unused curation
		}
		src.used.mark("SkipServices", service)
		reason := src.curation.SkipServices[service]
		if reason == "" {
			failures = append(failures, errorf("SkipServices %s has no reason", service))
		}
		omitted.reasons[service] = reason
	}
	answering, untargeted := []string{}, []string{}
	for _, service := range sortedKeys(src.services) {
		description := src.services[service]
		if _, skipped := omitted.reasons[service]; skipped {
			continue
		}
		switch {
		case description.Response != nil && !description.Response.Optional:
			answering = append(answering, src.kind+"."+service)
			omitted.reasons[service] = "it only answers with data"
		case description.Target == nil:
			untargeted = append(untargeted, src.kind+"."+service)
			omitted.reasons[service] = "it targets no entity"
		}
	}
	if len(answering) > 0 {
		omitted.notes = append(omitted.notes, fmt.Sprintf("No method for %s, which only answer with data: call api.Client.CallServiceForResponse.", listOf(answering)))
	}
	if len(untargeted) > 0 {
		omitted.notes = append(omitted.notes, fmt.Sprintf("No method for %s, which target no entity: call api.Client.CallService.", listOf(untargeted)))
	}
	return omitted, errors.Join(failures...)
}

// verbs are the names a service may go by in an option name: open_cover is
// "open" in payload_open, alarm_arm_away is "arm_away", turn_on is "on".
func (src source) verbs(service string) []string {
	words := strings.Split(src.kind, "_")
	candidates := []string{service}
	for _, suffix := range []string{src.kind, words[len(words)-1]} {
		if verb, ok := strings.CutSuffix(service, "_"+suffix); ok {
			candidates = append(candidates, verb)
		}
	}
	for _, prefix := range []string{src.kind, words[0], "turn"} {
		if verb, ok := strings.CutPrefix(service, prefix+"_"); ok {
			candidates = append(candidates, verb)
		}
	}
	return candidates
}

// payloadSetting is the payload of a command: an optional text option and its
// default, from core's schema, from the fallback options or from curation.
func (src source) payloadSetting(option configField, fallbacks ...configField) (Setting, error) {
	if option.typ != curate.String.Opt() {
		return Setting{}, errorf("the payload option %s is %s, not an optional string", option.key, option.typ)
	}
	ref := option.ref()
	setting := Setting{Ref: &ref, Key: option.key}
	curated, ok := lookup(src.used, "PayloadDefaults", src.curation.PayloadDefaults, option.key)
	for _, from := range append([]configField{option}, fallbacks...) {
		if setting.Default = stringDefault(from); setting.Default != "" {
			break
		}
	}
	switch {
	case ok && setting.Default != "":
		return setting, errorf("PayloadDefaults %s: core's schema has the default %q: remove the entry", option.key, setting.Default)
	case ok:
		setting.Default = curated
	case setting.Default == "":
		return setting, errorf("core's schema has no default for %s: give the payload in curate PayloadDefaults", option.key)
	}
	return setting, nil
}

// publishTo is the MQTT side of an action publishing to topic.
func (src source) publishTo(topic string, payload Setting) *actionTopic {
	return &actionTopic{
		topic:    src.config[topic],
		template: src.config.optional(strings.TrimSuffix(topic, "_topic") + "_template"),
		payload:  payload,
	}
}

// powerBinding is how turn_on and turn_off travel over MQTT; both fields are
// empty when they do not.
type powerBinding struct {
	topic   *powerTopic
	actions actionBindings
}

// bindPower binds turn_on and turn_off to the power topic: the one named so,
// else the command topic, when the platform has both payloads.
func bindPower(src source, offered []string) (powerBinding, error) {
	on, off := src.config.optional("payload_on"), src.config.optional("payload_off")
	if on == nil || off == nil || !slices.Contains(offered, "turn_on") || !slices.Contains(offered, "turn_off") {
		return powerBinding{}, nil
	}
	topic := "power_command_topic"
	if !src.isCommand(topic) {
		topic = "command_topic"
	}
	if !src.isCommand(topic) {
		return powerBinding{}, nil
	}
	onPayload, errOn := src.payloadSetting(*on)
	offPayload, errOff := src.payloadSetting(*off)
	binding := powerBinding{
		topic: &powerTopic{topic: src.config[topic], on: onPayload, off: offPayload},
		actions: actionBindings{
			"turn_on":  src.publishTo(topic, onPayload),
			"turn_off": src.publishTo(topic, offPayload),
		},
	}
	for _, bound := range binding.actions {
		bound.power = true
	}
	return binding, errors.Join(errOn, errOff)
}

// bindPayloads binds a service to the command topic when the platform has a
// payload option named after it.
func bindPayloads(src source, offered []string) (actionBindings, error) {
	bound := actionBindings{}
	if !src.isCommand("command_topic") {
		return bound, nil
	}
	failures := []error{}
	for _, service := range offered {
		for _, verb := range src.verbs(service) {
			option := src.config.optional("payload_" + verb)
			if option == nil {
				continue
			}
			payload, err := src.payloadSetting(*option)
			if err != nil {
				failures = append(failures, err)
			}
			bound[service] = src.publishTo("command_topic", payload)
			break
		}
	}
	return bound, errors.Join(failures...)
}

// bindNamedTopics binds a service to the command topic named after it. With no
// payload option, core publishes the service's name (lawn_mower).
func bindNamedTopics(src source, offered []string, taken topicSet) actionBindings {
	bound := actionBindings{}
	for _, service := range offered {
		topic := service + "_command_topic"
		if src.isCommand(topic) && !taken[topic] && len(requiredFields(src.services[service])) == 0 {
			bound[service] = src.publishTo(topic, Setting{Default: service})
		}
	}
	return bound
}

func requiredFields(service spec.Service) []string {
	required := []string{}
	for key, field := range service.FlatFields() {
		if field.Required {
			required = append(required, key)
		}
	}
	slices.Sort(required)
	return required
}

// setterName is what a service sets: set_fan_mode and select_option set
// "fan_mode" and "option". Other services set nothing.
func setterName(service string) (string, bool) {
	for _, prefix := range []string{"set_", "select_"} {
		if name, ok := strings.CutPrefix(service, prefix); ok {
			return name, true
		}
	}
	return "", false
}

// valueField is the data field carrying the value a setter sets: the one named
// after it, else the only required one.
func (src source) valueField(service, sets string) (string, bool) {
	fields := src.services[service].FlatFields()
	for _, key := range []string{sets, strings.TrimPrefix(sets, src.kind+"_")} {
		if _, ok := fields[key]; ok {
			return key, true
		}
	}
	if required := requiredFields(src.services[service]); len(required) == 1 {
		return required[0], true
	}
	return "", false
}

// setterTopic is the command topic a setter publishes to: the one named after
// the service or after what it sets, else the only one core's method of that
// name uses, else the plain command topic for the domain's one value.
func (src source) setterTopic(service, sets string) string {
	if src.domain.MQTT == nil {
		return ""
	}
	name := strings.TrimPrefix(sets, src.kind+"_")
	for _, candidate := range []string{service + "_topic", name + "_command_topic"} {
		if src.isCommand(candidate) {
			return candidate
		}
	}
	for _, method := range []string{service, "set_native_" + name} {
		used := filter(src.domain.MQTT.Wiring.Commands[method], src.isCommand)
		if len(used) == 1 {
			return used[0]
		}
	}
	if (name == "value" || name == "option") && src.isCommand("command_topic") {
		return "command_topic"
	}
	return ""
}

// leftoverActions makes a method of every service no capability sets, with the
// option functions of their data fields. bound are their MQTT sides.
func leftoverActions(src source, services []string, bound actionBindings, capabilities []capability) ([]action, []ServiceOption, error) {
	actions := []action{}
	options := []ServiceOption{}
	failures := []error{}
	for _, service := range services {
		a := action{name: camelCase(service), service: service, mqtt: bound[service]}
		declared, err := src.serviceOptions(service)
		failures = append(failures, err)
		a.options = len(declared) > 0
		for _, option := range declared {
			options, err = declareOption(options, option)
			failures = append(failures, err)
		}
		actions = append(actions, a)
	}
	failures = append(failures, checkBoundFields(src, capabilities, actions))
	return actions, options, errors.Join(failures...)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := keysOf(m)
	slices.Sort(keys)
	return keys
}

// serviceOptions are the option functions of a service's data fields.
func (src source) serviceOptions(service string) ([]ServiceOption, error) {
	fields := src.services[service].FlatFields()
	options := []ServiceOption{}
	failures := []error{}
	for _, key := range sortedKeys(fields) {
		option, ok, err := src.serviceOption(service, key, fields[key])
		switch {
		case err != nil:
			failures = append(failures, err)
		case ok:
			options = append(options, option)
		}
	}
	return options, errors.Join(failures...)
}

func (src source) serviceOption(service, key string, field spec.ServiceField) (ServiceOption, bool, error) {
	name := service + "." + key
	adjust, curated := lookup(src.used, "ServiceFields", src.curation.ServiceFields, name)
	option := ServiceOption{Name: camelCase(key), Key: key, Type: adjust.Type}
	switch {
	case curated && adjust.Omit != "":
		return option, false, nil
	case !adjust.Type.IsZero() && adjust.Reason == "":
		return option, false, errorf("ServiceFields %s: the curated type has no reason", name)
	}
	selected, known := curate.SelectorTypes[field.SelectorKind()]
	switch {
	case !adjust.Type.IsZero() && known:
		return option, false, errorf("ServiceFields %s: core's selector %q has a type now: remove the curated type", name, field.SelectorKind())
	case !adjust.Type.IsZero():
		return option, true, nil
	case !known:
		return option, false, errorf("service field %s has the selector %q, which has no Go type: add a ServiceFields entry", name, field.SelectorKind())
	}
	if field.Multiple() && !selected.Slice {
		selected = selected.List()
	}
	option.Type = selected
	return option, true, nil
}

// declareOption returns options with option; services sharing a data key share
// one function.
func declareOption(options []ServiceOption, option ServiceOption) ([]ServiceOption, error) {
	i := slices.IndexFunc(options, func(o ServiceOption) bool { return o.Name == option.Name })
	if i < 0 {
		return append(options, option), nil
	}
	if options[i] != option {
		return options, errorf("the service option %s is both %s of %q and %s of %q: omit one in ServiceFields with a reason",
			option.Name, options[i].Type, options[i].Key, option.Type, option.Key)
	}
	return options, nil
}

// checkBoundFields refuses a data field of a service bound to setters that no
// parameter carries, unless curated as omitted: it would vanish silently.
func checkBoundFields(src source, capabilities []capability, actions []action) error {
	carried := map[string]map[string]bool{}
	carry := func(service, key string) {
		if carried[service] == nil {
			carried[service] = map[string]bool{}
		}
		carried[service][key] = true
	}
	for _, c := range capabilities {
		if c.service != nil {
			carry(c.service.name, c.service.key)
		}
	}
	for _, setter := range src.curation.Setters {
		for _, param := range setter.Params {
			carry(setter.Service, param.Key)
		}
	}
	failures := []error{}
	for _, service := range sortedKeys(carried) {
		// A service that also has an action exposes every field as an option.
		if slices.ContainsFunc(actions, func(a action) bool { return a.service == service }) {
			continue
		}
		for _, key := range sortedKeys(src.services[service].FlatFields()) {
			if carried[service][key] {
				continue
			}
			name := service + "." + key
			adjust, ok := lookup(src.used, "ServiceFields", src.curation.ServiceFields, name)
			if !ok || adjust.Omit == "" {
				failures = append(failures, errorf("service field %s has no parameter: omit it in ServiceFields with a reason", name))
			}
		}
	}
	return errors.Join(failures...)
}
