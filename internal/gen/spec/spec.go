// Package spec owns what upstream says: what internal/gen/extract reads out of
// Home Assistant core, committed as JSON under core/, and the service catalog
// dumped from a running Home Assistant. It holds no naming or typing
// decisions; those are made by package model from these facts and package
// curate.
//
// The JSON is the review surface for upstream drift: `make fetch-spec`
// rewrites it, and its diff says what changed.
//
// Types are written in a small grammar (see TypeName constants):
// scalar names, "list[T]", "map[T]", "enum:Name" and "struct:Name".
package spec

import "encoding/json"

// Spec is everything read from Home Assistant core.
type Spec struct {
	// Domains are the entity platforms and the other MQTT platforms, sorted by
	// Kind.
	Domains []Domain
	API     API
	Icons   Icons
}

// Domain is one entity domain as core declares it.
type Domain struct {
	// Kind is Home Assistant's name for the domain: "water_heater".
	Kind string `json:"kind"`
	// Entity is nil for domains that only exist in MQTT (tag, device_trigger).
	Entity *Entity `json:"entity,omitempty"`
	// MQTT is nil for domains MQTT discovery does not know.
	MQTT *Platform `json:"mqtt,omitempty"`
	// ServiceDescriptions are core's one-line descriptions of the domain's
	// services (strings.json).
	ServiceDescriptions map[string]string `json:"serviceDescriptions,omitempty"`
}

// Entity is what a domain's entity classes publish.
type Entity struct {
	// Attributes are the state attributes, sorted by wire name.
	Attributes []Attribute `json:"attributes"`
	State      State       `json:"state"`
	Enums      []Enum      `json:"enums,omitempty"`
	// Structs are the TypedDicts and dataclasses of the entity's interface.
	Structs []Struct `json:"structs,omitempty"`
}

// Attribute is a state attribute or a structure field.
type Attribute struct {
	// Name is the key on the wire.
	Name string `json:"name"`
	// Property is the Python property holding the value, for attributes.
	Property string `json:"property,omitempty"`
	Type     string `json:"type,omitempty"`
	Nullable bool   `json:"nullable,omitempty"`
	// Description is core's English name of the attribute.
	Description string `json:"description,omitempty"`
	// Values are the values core translates for a text attribute: the
	// built-in vocabulary, which integrations may extend.
	Values []string `json:"values,omitempty"`
	// Unresolved says why no type could be read; curation must give one.
	Unresolved string `json:"unresolved,omitempty"`
}

// State describes the entity state.
type State struct {
	// Reads are the properties the state is computed from.
	Reads []string `json:"reads,omitempty"`
	// OnOff says the state is "on" or "off".
	OnOff bool `json:"onOff,omitempty"`
	// Property is the property the state is, if it is one.
	Property string `json:"property,omitempty"`
	// Type is that property's, where core annotates one.
	Type string `json:"type,omitempty"`
	// Enum names the enum the state holds, if any.
	Enum string `json:"enum,omitempty"`
	// Values are the state values core translates.
	Values []string `json:"values,omitempty"`
}

// Enum is a StrEnum or, with Flags, an IntFlag.
type Enum struct {
	Name    string   `json:"name"`
	Flags   bool     `json:"flags,omitempty"`
	Members []Member `json:"members"`
}

// Member is one member of an Enum. Value is a string, or the integer of a flag.
type Member struct {
	Name  string          `json:"name"`
	Value json.RawMessage `json:"value"`
}

// Struct is a TypedDict or dataclass.
type Struct struct {
	Name   string      `json:"name"`
	Fields []Attribute `json:"fields"`
	// NotOnTheWire names a field holding something only Python can: the
	// structure is never serialized.
	NotOnTheWire string `json:"notOnTheWire,omitempty"`
}

// Platform is the MQTT discovery platform of a domain.
type Platform struct {
	// Variants are the values of the "schema" option that select different
	// option sets (light: basic, json, template).
	Variants []string `json:"variants,omitempty"`
	// Fields are the discovery options, sorted by name.
	Fields []Option `json:"fields"`
	Wiring Wiring   `json:"wiring"`
}

// Option is one discovery option.
type Option struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable,omitempty"`
	Required bool   `json:"required,omitempty"`
	// Group names options that exclude or require each other.
	Group string `json:"group,omitempty"`
	// Variants lists the variants having the option, empty for all.
	Variants []string `json:"variants,omitempty"`
	// Default is the schema's default as JSON, nil for none.
	Default json.RawMessage `json:"default,omitempty"`
	// Values are the allowed values, empty for any.
	Values []json.RawMessage `json:"values,omitempty"`
	// Description is core's, from the MQTT configuration dialog.
	Description string `json:"description,omitempty"`
}

// Wiring is what the platform's code does with its options.
type Wiring struct {
	// Subscriptions maps a topic option to the entity attributes its messages
	// update.
	Subscriptions map[string][]string `json:"subscriptions"`
	// Commands maps an entity method to the options it uses.
	Commands map[string][]string `json:"commands"`
	// Seeds maps an option to the entity attribute it is copied into.
	Seeds map[string]string `json:"seeds"`
	// Fallbacks maps an option to the one the platform reads where it is unset
	// or empty.
	Fallbacks map[string]string `json:"fallbacks"`
}

// API is the surface of the REST and WebSocket APIs.
type API struct {
	// REST lists endpoints as "<METHOD> <path>", sorted.
	REST []string `json:"rest"`
	// WebSocket lists the registered command types, sorted.
	WebSocket []string `json:"websocket"`
}

// Icons are the Material Design Icon names Home Assistant's frontend ships.
type Icons struct {
	Version string   `json:"version"`
	Names   []string `json:"names"`
}
