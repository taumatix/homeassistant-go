// Package curate owns what Home Assistant core does not say. Package model
// derives types, wire names, feature bits, payload defaults and the mapping of
// MQTT topics onto methods and attributes from the spec; an entry here is a
// decision or a fact the spec has no source for.
//
// Everything here is checked against the spec by package model: an entry that
// no longer matches anything upstream fails generation, and so does a place
// where information is missing and no entry gives it. A domain with nothing to
// decide has no entry at all.
package curate

// Domain is everything hand-known about one domain. The zero value means the
// derivation needs no help.
type Domain struct {
	// Attributes types the state attributes core's code does not annotate,
	// keyed by wire name.
	Attributes map[string]Field
	// PayloadDefaults gives the payload of a command whose option has no
	// default in core's schema, keyed by option.
	PayloadDefaults map[string]string

	// SkipStructs gives the reason for leaving out a structure of the entity's
	// interface which cannot travel: a field holds something only Python can.
	// Every such structure needs an entry, so that none disappears unseen.
	SkipStructs map[string]string

	// Retired lists, by core enum class, members core has removed which the
	// package keeps: older servers still send them, and programs name them.
	Retired map[string][]RetiredMember

	// NoServices says why the service catalog has none for this domain. It is
	// required for an entity domain the catalog does not mention.
	NoServices string
	// NoDevice says why a domain with an MQTT platform gets no Device.
	NoDevice string
	// SkipServices maps services that get no method to the reason. Services
	// which only answer with data, or target no entity, need no entry.
	SkipServices map[string]string
	// ServiceFields gives the type of service data fields whose selector the
	// generator has no rule for, keyed "service.field", or omits one that no
	// parameter carries.
	ServiceFields map[string]Field

	// Setters declares setters with several parameters: core publishes each to
	// a topic of its own from one method, and names no parameter.
	Setters []Setter
	// ReplacedTopics are the command topics only a Setter publishes to: they get
	// no method of their own.
	ReplacedTopics []string
	// IgnoredTopics are topic options the controller and device leave alone,
	// with the reason. They stay in Config.
	IgnoredTopics map[string]string

	// DeviceGates serves a capability's default topics only when one of these
	// options is set. The default is the capability's option list.
	DeviceGates map[string][]string
	// DeviceSkip gives capabilities no default topic, callback or report.
	DeviceSkip []string
	// DeviceOptions declares With<Name> device options setting numeric options.
	DeviceOptions []DeviceOption
	// DefaultTopics names the default of a topic option no capability binds,
	// where the derived default (a required option, under its own name) is
	// wrong or core's cross-option checks require one.
	DefaultTopics []DefaultTopic

	// Notes are added to the package documentation.
	Notes []string

	// NoIntegrationPage and NoDeveloperPage say why Home Assistant publishes no
	// such page about the domain, so that nothing links to it.
	NoIntegrationPage string
	NoDeveloperPage   string
}

// RetiredMember is an enum member core no longer declares.
type RetiredMember struct {
	// Name and Value are core's, as they were.
	Name  string
	Value string
	// Since is the release which removed it.
	Since string
}

// Field decides one attribute or service field.
type Field struct {
	// Type is the type core does not give.
	Type Type
	// Omit leaves the field out, for this reason.
	Omit string
	// Reason is why Type is what it is. Required with Type.
	Reason string
}

// Setter is a setter with several parameters, calling one service and
// publishing each parameter to a topic of its own.
type Setter struct {
	// Name is the method suffix: Set<Name>.
	Name    string
	Service string
	Params  []SetterParam
}

// SetterParam is one numeric parameter of a Setter.
type SetterParam struct {
	// Name is the Go parameter name, Key the service data key.
	Name string
	Key  string
	// CommandTopic is the option naming the topic the parameter is published to.
	CommandTopic string
}

// DeviceOption declares With<Name>, setting numeric options.
type DeviceOption struct {
	Name    string
	Options []string
}

// DefaultTopic defaults the topic option to <base>/<Suffix>, unless one of the
// UnlessSet options was set by the caller.
type DefaultTopic struct {
	Option    string
	Suffix    string
	UnlessSet []string
}

// because gives every name the same reason.
func because(reason string, names ...string) map[string]string {
	reasons := make(map[string]string, len(names))
	for _, name := range names {
		reasons[name] = reason
	}
	return reasons
}

// omitted leaves every named field out, for the same reason.
func omitted(reason string, names ...string) map[string]Field {
	fields := make(map[string]Field, len(names))
	for _, name := range names {
		fields[name] = Field{Omit: reason}
	}
	return fields
}

// skipped leaves every named structure out, for the same reason.
func skipped(reason string, names ...string) map[string]string { return because(reason, names...) }

// forced types a field core does not.
func forced(t Type, reason string) Field { return Field{Type: t, Reason: reason} }
