package model

import (
	"maps"
	"slices"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// source is what the derivation reads: one entity domain as core declares it,
// as the earlier steps of Build typed it, and its curation. No step changes it
// (used only records which curation entries matched something).
type source struct {
	kind     string
	domain   spec.Domain
	services map[string]spec.Service

	// config has the options the controller and device may use, order their
	// names, sorted.
	config     configIndex
	order      []string
	attributes attributeList
	enums      []Enum
	enumNames  map[string]string

	curation curate.Domain
	used     usage
	// entityTopic is the option naming the entity state's topic, "" for none.
	entityTopic string
}

func (b *builder) source() source {
	s := source{
		kind: b.kind, domain: b.domain, services: b.services,
		config: b.config, order: b.configOrder, attributes: b.attributes,
		enums: b.pkg.Enums, enumNames: b.enumNames,
		curation: b.curation, used: b.used,
	}
	s.entityTopic = s.findEntityTopic()
	return s
}

// interactions is what an entity can be told and what it reports: what the
// controller and the served device are generated from.
type interactions struct {
	// capabilities are in the order the generated code serves them.
	capabilities []capability
	// actions are the service methods not tied to a capability, by service.
	actions []action
	// power is the on/off command topic, nil for none.
	power *powerTopic
	// options are the option functions of the actions' data fields.
	options []ServiceOption
	// notes are added to the package documentation.
	notes []string
	// ledger is what became of every service and topic.
	ledger ledgerReport
}

// stateEnum is the enum of the entity state, "" for none.
func (in interactions) stateEnum() string {
	for _, c := range in.capabilities {
		if c.entity != nil && c.entity.kind == stateEnum {
			return c.valueType.Name
		}
	}
	return ""
}

// topicSet names the topic options already spoken for.
type topicSet map[string]bool

// with returns the set with topics added; t itself does not change.
func (t topicSet) with(topics ...string) topicSet {
	next := topicSet{}
	maps.Copy(next, t)
	for _, topic := range topics {
		next[topic] = true
	}
	return next
}

// without returns the names which are in none of the excluded lists.
func without(names []string, excluded ...[]string) []string {
	return filter(names, func(name string) bool {
		return !slices.ContainsFunc(excluded, func(list []string) bool { return slices.Contains(list, name) })
	})
}

// deriveInteractions decides what becomes of every service and topic of an
// entity domain.
//
// Each step is given the services still without a role and the topics already
// taken, and returns what it decided; this function alone carries a decision
// from one step to the next. Services go first, because a service says what a
// command topic is for: power, then payload_<verb> options, then setters, then
// topics named after a service. The command topics no service uses follow,
// then the state topics. account checks at the end that nothing was lost.
func deriveInteractions(src source) (interactions, error) {
	none := interactions{}
	omitted, err := omitServices(src)
	if err != nil {
		return none, err
	}
	reserved, err := reserveTopics(src)
	if err != nil {
		return none, err
	}
	offered := without(sortedKeys(src.services), sortedKeys(omitted.reasons))

	power, err := bindPower(src, offered)
	if err != nil {
		return none, err
	}
	payloads, err := bindPayloads(src, without(offered, sortedKeys(power.actions)))
	if err != nil {
		return none, err
	}
	// These actions leave their command topic open to a setter, which then
	// shares it with them.
	shared := merge(power.actions, payloads)
	taken := reserved.topics().with(shared.topics()...)

	setters, err := setterCapabilities(src, without(offered, sortedKeys(shared)), shared, taken)
	if err != nil {
		return none, err
	}
	taken = taken.with(setters.topics()...)

	named := bindNamedTopics(src, without(offered, sortedKeys(shared), setters.services()), taken)
	taken = taken.with(named.topics()...)

	commands, err := commandCapabilities(src, taken)
	if err != nil {
		return none, err
	}
	taken = taken.with(commands.topics()...)

	state, err := entityStateCapability(src, taken)
	if err != nil {
		return none, err
	}
	taken = taken.with(state.topics()...)

	reports, err := reportCapabilities(src, taken)
	if err != nil {
		return none, err
	}

	found := setters.plus(commands).plus(state).plus(reports)
	capabilities := inServedOrder(found.capabilities)
	actions, options, err := leftoverActions(src, without(offered, setters.services()), merge(shared, named), capabilities)
	if err != nil {
		return none, err
	}
	derived := interactions{
		capabilities: capabilities, actions: actions, power: power.topic,
		options: options, notes: omitted.notes,
	}
	derived.ledger, err = account(src, omitted, reserved, found.dropped, derived)
	return derived, err
}

// merge returns the bindings of both, which are of different services.
func merge(first, second actionBindings) actionBindings {
	all := actionBindings{}
	maps.Copy(all, first)
	maps.Copy(all, second)
	return all
}
