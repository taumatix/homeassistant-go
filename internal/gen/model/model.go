// Package model derives a typed model of each domain package from package spec
// (what Home Assistant core says), the service catalog and package curate (what
// core does not say).
// Every naming, typing and wiring decision is made here, and so is every drift
// check: anything upstream says that the model would drop, and anything curated
// that matches nothing, fails the build of the model. Package emit only prints
// the result.
//
// build.go is the entry point and shows the steps in order. derive.go shows how
// services and MQTT topics become methods: the steps and what passes between
// them. outcomes.go checks that each service and topic ended as exactly one
// thing.
package model

import "github.com/taumatix/homeassistant-go/internal/gen/curate"

// Package is everything one domain package declares.
type Package struct {
	// Domain is Home Assistant's name: "water_heater".
	Domain string
	// Name is the Go package name: "waterheater".
	Name string
	// Doc is the package documentation, one line per element.
	Doc []string
	// Links are Home Assistant's own pages about the domain.
	Links []Link
	// Services says what became of each service in the catalog.
	Services []ServiceOutcome

	// Enums are the enum and feature flag types, sorted by name.
	Enums []Enum
	// Structs are the structures besides Attributes and Config, sorted by name.
	Structs []Struct
	// Attributes are the typed state attributes, nil without a controller.
	Attributes *Struct
	// Config is the MQTT discovery config, nil without an MQTT integration.
	Config *Struct
	// Entity is the controller, nil for domains that are not entities.
	Entity *Entity
	// Device is the served entity, nil when the domain cannot be served.
	Device *Device
}

// Struct is a struct type.
type Struct struct {
	Name   string
	Doc    []string
	Fields []Field
}

// Field is a struct field.
type Field struct {
	Name string
	Type curate.Type
	// JSON is the key on the wire.
	JSON string
	Doc  string
	// Default is the schema's default, "" for none.
	Default string
	// Usage says what the library does with a discovery option, one sentence
	// per element.
	Usage []string
}

// ServiceOutcome is what became of one service Home Assistant offers: the
// methods which call it, or why none does.
type ServiceOutcome struct {
	Service string
	Methods []string
	LeftOut string
}

// Enum is a string enum, or a set of feature flags.
type Enum struct {
	Name string
	Doc  []string
	// Flags makes it a uint64 bit set.
	Flags  bool
	Values []EnumValue
	// DeclareUnknown adds <Name>Unknown, for enums whose members do not include
	// it.
	DeclareUnknown bool
	// Open keeps a value the enum does not list as it is, instead of reading
	// it as unknown.
	Open bool
}

// EnumValue is one member.
type EnumValue struct {
	Name string
	Doc  string
	// Wire is the value Home Assistant serializes.
	Wire string
	// Spellings are every string FromString accepts, Wire first.
	Spellings []string
	// Bit is the flag's pinned position.
	Bit int
}

// Entity is a domain's controller.
type Entity struct {
	// StateEnum is the enum of the entity state, "" for none.
	StateEnum      string
	Methods        []Method
	ServiceOptions []ServiceOption
	Description    Description
}

// Method is an Entity method carrying out one command.
type Method struct {
	Name string
	// Doc says what the method does on each transport.
	Doc    string
	Params []Param
	// Options makes the method take ...entity.ServiceOption.
	Options bool
	// Command names the command in error messages.
	Command string
	// Service is "" when Home Assistant has none.
	Service string
	Data    []DataEntry
	// Publishes is empty when the command does not exist over MQTT.
	Publishes []Publish
}

// Param is a method parameter.
type Param struct {
	Name string
	Type curate.Type
}

// DataEntry sets the service data field Key from the parameter Param.
type DataEntry struct {
	Key   string
	Param string
}

// Publish is one MQTT message of a command; the keys name config options.
type Publish struct {
	// Name is "" when the command's name applies.
	Name        string
	TopicKey    string
	TemplateKey string
	Payload     Payload
	// PayloadKey overrides a literal payload, "" when fixed.
	PayloadKey string
}

// Payload is a literal string, or the parameter Param encoded as Value.
type Payload struct {
	Literal string
	Param   string
	Value   ValueKind
}

// ValueKind is how a value travels as an MQTT payload.
type ValueKind int

// The kinds of value.
const (
	// ValueText travels as is.
	ValueText ValueKind = iota
	// ValueNumber travels as a decimal number.
	ValueNumber
	// ValueEnum travels as the enum's string.
	ValueEnum
	// ValueBool has no payload of its own.
	ValueBool
)

// ServiceOption is a function setting one optional service data field.
type ServiceOption struct {
	Name string
	Key  string
	Type curate.Type
}

// Description says how an MQTT transport assembles the entity state.
type Description struct {
	Seeds  []Seed
	Topics []StateTopic
	// ValueTemplate says the config-wide value_template applies.
	ValueTemplate bool
}

// Seed copies a config option into an attribute.
type Seed struct {
	ConfigKey string
	Attribute string
	Type      SeedType
}

// SeedType is what a seeded option is coerced to, named after the runtime's
// constant: "SeedNumber".
type SeedType string

// The seed types.
const (
	SeedText     SeedType = "SeedText"
	SeedNumber   SeedType = "SeedNumber"
	SeedInteger  SeedType = "SeedInteger"
	SeedBool     SeedType = "SeedBool"
	SeedTextList SeedType = "SeedTextList"
	// SeedIntegerList is a list of whole numbers, such as tilt positions.
	SeedIntegerList SeedType = "SeedIntegerList"
)

// StateTopic is a state topic; a nil Decoder only records activity.
type StateTopic struct {
	TopicKey    string
	TemplateKey string
	Decoder     *Decoder
}

// DecoderKind names how a state payload becomes part of the snapshot.
type DecoderKind int

// The decoders. The first four set the entity state, the rest an attribute.
const (
	DecodeEnumState DecoderKind = iota
	DecodeRawState
	DecodeLowerState
	DecodePowerState
	DecodeNumber
	DecodeInteger
	DecodeRequiredNumber
	DecodeRequiredInteger
	DecodeText
	DecodeRequiredText
)

// Decoder is a state topic's decoder.
type Decoder struct {
	Kind      DecoderKind
	Attribute string
	// Power is set for DecodePowerState.
	Power *PowerPayloads
}

// PowerPayloads are what a state topic says when on and off.
type PowerPayloads struct{ On, Off Setting }

// Device is a domain's served entity.
type Device struct {
	// DeviceDetails says the config has a device block.
	DeviceDetails bool
	Options       []Option
	Callbacks     []Callback
	// Defaults give topics under the device's base topic, in order.
	Defaults []DefaultGroup
	// Availability is the availability topic.
	Availability ConfigRef
	// PayloadAvailable and PayloadNotAvailable are nil when the config has no
	// such options.
	PayloadAvailable    *ConfigRef
	PayloadNotAvailable *ConfigRef
	StateTopics         []ConfigRef
	Reports             []Report
	// ExpireAfter says the config has expire_after, which retained state would
	// outlive.
	ExpireAfter bool
}

// ConfigRef is a field of the Config struct.
type ConfigRef struct {
	Field string
	Type  curate.Type
}

// Option is a device option function.
type Option struct {
	Name string
	Doc  string
	// Params of a Strings option is its single variadic parameter.
	Params []Param
	// Strings assigns the variadic enum or string parameter to a []string
	// field; otherwise each parameter is assigned to a pointer field.
	Strings bool
	Fields  []ConfigRef
}

// Callback is a command the device serves: On<Name>Command.
type Callback struct {
	// Method is "OnFanModeCommand", Member the field holding the function.
	Method string
	Member string
	Doc    string
	// Value is the callback's argument, nil for a trigger.
	Value *Param
	Topic ConfigRef
	// Parse says how the payload becomes Value.
	Parse ValueKind
	// On and Off are the payloads of a power topic (Parse is ValueBool), or in
	// On the payload a trigger fires on.
	On, Off Setting
}

// Setting is a config option with a default: the value of Ref when it is set,
// else that of the first of Fallbacks which is, else Default. A nil Ref is
// always Default. With Fallbacks, an empty value counts as unset.
type Setting struct {
	Ref *ConfigRef
	// Key is the option Ref is the field of.
	Key       string
	Fallbacks []SettingOption
	Default   string
}

// SettingOption is an option standing in for the one of a Setting.
type SettingOption struct {
	Ref ConfigRef
	Key string
}

// Keys are the options of the setting, in the order they apply.
func (s Setting) Keys() []string {
	keys := []string{s.Key}
	for _, fallback := range s.Fallbacks {
		keys = append(keys, fallback.Key)
	}
	return keys
}

// DefaultGroup defaults topics, when one of Gates is set and none of Unless.
type DefaultGroup struct {
	Gates  []ConfigRef
	Unless []ConfigRef
	Topics []DefaultTopic
}

// DefaultTopic defaults a config topic to <base>/<Suffix>.
type DefaultTopic struct {
	Field  ConfigRef
	Suffix string
}

// Report is a method publishing to a state topic.
type Report struct {
	// Method is "ReportFanMode".
	Method string
	Doc    []string
	// Name names the report in error messages.
	Name  string
	Param Param
	Topic ConfigRef
	// Value says how Param becomes the payload; ValueBool picks On or Off.
	Value   ValueKind
	On, Off Setting
}
