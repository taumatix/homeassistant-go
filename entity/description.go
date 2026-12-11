package entity

import (
	"strconv"
	"strings"
)

// Description is what a transport needs to know about a domain. Each domain
// package declares one.
type Description struct {
	// Domain is Home Assistant's name for it: "light", "water_heater".
	Domain string
	// MQTT says how the state of a discovered entity is assembled.
	MQTT MQTTState
}

// MQTTState assembles a Snapshot from a discovery config and its state topics.
type MQTTState struct {
	// Seeds copy static config options into the initial attributes.
	Seeds []Seed
	// Topics are the state topics to watch.
	Topics []StateTopic
	// ValueTemplate reports that the config's value_template applies to every
	// state topic without a template of its own.
	ValueTemplate bool
}

// Seed copies the config option ConfigKey into the attribute Attribute.
type Seed struct {
	ConfigKey string
	Attribute string
	// Type is what the option is coerced to on the way.
	Type SeedType
}

// SeedType is the type of the attribute a seed fills.
type SeedType int

// The seed types.
const (
	// SeedVerbatim copies the option as it is.
	SeedVerbatim SeedType = iota
	SeedText
	SeedNumber
	SeedInteger
	SeedBool
	SeedTextList
	SeedIntegerList
)

// StateTopic is one state topic of a discovery config.
type StateTopic struct {
	// TopicKey names the config option holding the topic.
	TopicKey string
	// TemplateKey names its template option, "" when the domain has none. A
	// topic with a template is skipped: only Home Assistant can render it.
	TemplateKey string
	// Decode folds a message into the snapshot; nil only records that a
	// message arrived.
	Decode Decoder
}

// Config is a discovery config as published, keyed by option name. The MQTT
// transport keeps its numbers as json.Number, so that they can be spelled as
// they were written.
type Config map[string]any

// String returns an option as Home Assistant reads a string option, and whether
// it is set to one: a number or a boolean is spelled as Python spells it
// (1, 1.0, True). A list, an object and null are no string.
func (c Config) String(key string) (string, bool) { return asText(c[key]) }

// StringOr returns a string option, or fallback when it is not set to one.
func (c Config) StringOr(key, fallback string) string {
	if value, ok := c.String(key); ok {
		return value
	}
	return fallback
}

// Decoder folds one state message into a snapshot. It must replace attribute
// values, never modify them in place: earlier snapshots share them.
type Decoder func(config Config, payload string, snapshot *Snapshot)

// EnumState makes the payload the entity state; "None" resets it to unknown.
func EnumState() Decoder {
	return func(_ Config, payload string, s *Snapshot) {
		if payload == "None" {
			payload = "unknown"
		}
		s.State = payload
	}
}

// RawState makes the payload the entity state, verbatim.
func RawState() Decoder {
	return func(_ Config, payload string, s *Snapshot) { s.State = payload }
}

// LowerState makes the lowercased payload the entity state ("LOCKED" -> "locked").
func LowerState() Decoder {
	return func(_ Config, payload string, s *Snapshot) { s.State = strings.ToLower(payload) }
}

// Payload is what a state topic says for one state: the first of the options
// Keys names that the config sets to something but "", else Default. A switch
// says state_on, else payload_on, else "ON".
type Payload struct {
	Keys    []string
	Default string
}

func (p Payload) in(config Config) string {
	for _, key := range p.Keys {
		if value, _ := config.String(key); value != "" {
			return value
		}
	}
	return p.Default
}

// PowerState maps the on and off payloads onto the states "on" and "off".
// Other payloads are lowercased.
func PowerState(on, off Payload) Decoder {
	return func(c Config, payload string, s *Snapshot) {
		switch payload {
		case on.in(c):
			s.State = "on"
		case off.in(c):
			s.State = "off"
		default:
			s.State = strings.ToLower(payload)
		}
	}
}

// Number sets a numeric attribute; a payload that is not a finite number
// clears it.
func Number(attribute string) Decoder {
	return func(_ Config, payload string, s *Snapshot) {
		value, err := strconv.ParseFloat(payload, 64)
		set(s, attribute, value, err == nil && finite(value))
	}
}

// Integer sets an integer attribute; a payload that is not an integer clears it.
func Integer(attribute string) Decoder {
	return func(_ Config, payload string, s *Snapshot) {
		value, err := strconv.Atoi(payload)
		set(s, attribute, value, err == nil)
	}
}

// RequiredNumber sets a numeric attribute that is always present; a payload
// that is not a finite number is ignored.
func RequiredNumber(attribute string) Decoder {
	return func(_ Config, payload string, s *Snapshot) {
		if value, err := strconv.ParseFloat(payload, 64); err == nil && finite(value) {
			set(s, attribute, value, true)
		}
	}
}

// RequiredInteger is RequiredNumber for an integer attribute; fractions are
// truncated.
func RequiredInteger(attribute string) Decoder {
	return func(_ Config, payload string, s *Snapshot) {
		if value, err := strconv.ParseFloat(payload, 64); err == nil && finite(value) {
			set(s, attribute, int(value), true)
		}
	}
}

// Text sets a string or enum attribute; "None" or an empty payload clears it.
func Text(attribute string) Decoder {
	return func(_ Config, payload string, s *Snapshot) {
		set(s, attribute, payload, payload != "" && payload != "None")
	}
}

// RequiredText sets a string attribute to the payload, verbatim.
func RequiredText(attribute string) Decoder {
	return func(_ Config, payload string, s *Snapshot) { set(s, attribute, payload, true) }
}

// set writes the attribute when present is true and removes it otherwise. It
// copies the map so that earlier snapshots keep their values.
func set(s *Snapshot, attribute string, value any, present bool) {
	attributes := make(map[string]any, len(s.Attributes)+1)
	for key, existing := range s.Attributes {
		attributes[key] = existing
	}
	if present {
		attributes[attribute] = value
	} else {
		delete(attributes, attribute)
	}
	s.Attributes = attributes
}
