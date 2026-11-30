package model

import (
	"slices"
	"strings"
)

// This file reads topic options; none of it decides what becomes of one.

// topicPrefix is what a topic option is about: "fan_mode_command_topic" and
// "fan_mode_state_topic" are about "fan_mode", "command_topic" about nothing.
func topicPrefix(key string) string {
	for _, suffix := range []string{"command_topic", "state_topic", "topic"} {
		if prefix, ok := strings.CutSuffix(key, suffix); ok {
			return strings.TrimSuffix(prefix, "_")
		}
	}
	return key
}

// subscribed are the attributes core's platform says a topic's messages update,
// and whether it subscribes to the topic at all.
func (src source) subscribed(key string) ([]string, bool) {
	if src.domain.MQTT == nil {
		return nil, false
	}
	attributes, ok := src.domain.MQTT.Wiring.Subscriptions[key]
	return attributes, ok
}

// isCommand says the option names a topic Home Assistant publishes to. What the
// platform subscribes to is a state topic whatever its validator says (vacuum
// validates its state_topic as one to publish to).
func (src source) isCommand(key string) bool {
	field, ok := src.config[key]
	if !ok || field.option.Type != "publish-topic" {
		return false
	}
	_, subscribed := src.subscribed(key)
	return !subscribed
}

// isState says the option names a topic Home Assistant subscribes to.
func (src source) isState(key string) bool {
	field, ok := src.config[key]
	if !ok || !strings.HasSuffix(field.option.Type, "-topic") {
		return false
	}
	return !src.isCommand(key)
}

// topicAttributes are the attributes core says a state topic's messages update.
func (src source) topicAttributes(key string) []string {
	subscribed, _ := src.subscribed(key)
	updated := []string{}
	for _, name := range subscribed {
		updated = append(updated, strings.TrimPrefix(name, "native_"))
	}
	return updated
}

// findEntityTopic is the topic of the entity state: state_topic, else the topic
// updating a property the state is computed from.
func (src source) findEntityTopic() string {
	if src.domain.MQTT == nil || src.domain.Entity == nil {
		return ""
	}
	if src.isState("state_topic") {
		return "state_topic"
	}
	reads := []string{}
	for _, name := range src.domain.Entity.State.Reads {
		reads = append(reads, strings.TrimPrefix(strings.TrimPrefix(name, "_attr_"), "native_"))
	}
	for _, key := range src.order {
		if src.isState(key) && slices.ContainsFunc(src.topicAttributes(key), func(a string) bool { return slices.Contains(reads, a) }) {
			return key
		}
	}
	return ""
}

// namedAttribute finds the attribute among candidates that a capability's name
// points at: the attribute of that name, else the current_ or target_ one, else
// the only one the name begins (color_temp: color_temp_kelvin).
func (src source) namedAttribute(name string, candidates []string) *attribute {
	allowed := func(a attribute) bool { return candidates == nil || slices.Contains(candidates, a.property) }
	for _, wanted := range []string{name, "current_" + name, "target_" + name, "current_" + src.kind + "_" + name} {
		for _, by := range []func(attribute) string{
			func(a attribute) string { return a.wire },
			func(a attribute) string { return a.property },
		} {
			if found := src.attributes.by(func(a attribute) bool { return allowed(a) && by(a) == wanted }); found != nil {
				return found
			}
		}
	}
	begun := []*attribute{}
	for i := range src.attributes {
		if a := &src.attributes[i]; allowed(*a) && strings.HasPrefix(a.wire, name+"_") && !strings.HasSuffix(a.wire, "s") {
			begun = append(begun, a)
		}
	}
	if len(begun) == 1 {
		return begun[0]
	}
	return nil
}

// topicAttribute is the attribute a state topic reports for a capability of
// that name: among those core says it updates, the one named so or the only
// one.
func (src source) topicAttribute(key, name string) *attribute {
	updated := src.topicAttributes(key)
	if found := src.namedAttribute(name, updated); found != nil {
		return found
	}
	known := []*attribute{}
	for _, property := range updated {
		if found := src.attributes.by(func(a attribute) bool { return a.property == property }); found != nil {
			known = append(known, found)
		}
	}
	if len(known) == 1 {
		return known[0]
	}
	return nil
}

// pairedState is the state topic named like a command topic.
func (src source) pairedState(command string, taken topicSet) string {
	if command == "command_topic" {
		return src.entityTopic
	}
	prefix := topicPrefix(command)
	for _, candidate := range []string{prefix + "_state_topic", prefix + "_topic"} {
		if candidate != command && src.isState(candidate) && !taken[candidate] {
			return candidate
		}
	}
	return ""
}

// stateTopicOf is the free state topic updating a property, the one which
// updates the least else (cover's position_topic updates the tilt too).
func (src source) stateTopicOf(property string, taken topicSet) string {
	best := ""
	for _, key := range src.order {
		if !src.isState(key) || taken[key] || key == src.entityTopic || !slices.Contains(src.topicAttributes(key), property) {
			continue
		}
		if best == "" || len(src.topicAttributes(key)) < len(src.topicAttributes(best)) {
			best = key
		}
	}
	return best
}

// stateTemplate is the template option of a state topic, nil for none. It is
// named after the topic; state_topic's may be the plain value_template.
func (src source) stateTemplate(key string) *configField {
	base := strings.TrimSuffix(key, "_topic")
	candidates := []string{base + "_template", base + "_value_template"}
	if prefix, ok := strings.CutSuffix(base, "state"); ok {
		candidates = []string{base + "_template", prefix + "state_value_template", prefix + "value_template"}
	}
	for _, candidate := range candidates {
		// Only state_topic itself owns the unprefixed value_template.
		if candidate == "value_template" && key != "state_topic" {
			continue
		}
		if template := src.config.optional(candidate); template != nil {
			return template
		}
	}
	return nil
}

// lowercaseState says the platform configures what it reads for each state
// (state_locked: "LOCKED"), so that the raw payload is the state in capitals.
func (src source) lowercaseState() bool {
	enum := src.domain.Entity.State.Enum
	for _, declared := range src.domain.Entity.Enums {
		if declared.Name != enum {
			continue
		}
		return slices.ContainsFunc(declared.Members, func(m specMember) bool {
			_, ok := src.config["state_"+strings.ToLower(m.Name)]
			return ok
		})
	}
	return false
}
