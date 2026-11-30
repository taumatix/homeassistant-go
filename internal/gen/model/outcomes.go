package model

import (
	"errors"
	"slices"
	"strings"
)

// outcomeKind is what became of a service or a topic option.
type outcomeKind string

const (
	// asSetter is a service a capability's Set method calls.
	asSetter outcomeKind = "a setter"
	// asAction is a service with a method of its own.
	asAction outcomeKind = "an action"
	// asCommand is a topic methods publish to. It is the one outcome several
	// methods may share.
	asCommand outcomeKind = "a command topic"
	// asState is a topic a capability reads its state from.
	asState outcomeKind = "a state topic"
	// asRuntime is a topic the hand-written runtime handles.
	asRuntime outcomeKind = "a topic of the runtime"
	// asSkipped is something left out, for the reason given.
	asSkipped outcomeKind = "left out"
)

type outcome struct {
	kind outcomeKind
	// why names the methods using it, or says why none does.
	why []string
}

// ledger holds the one outcome of every service and topic option.
type ledger struct {
	kind             string
	services, topics map[string]outcome
	failures         []error
}

func newLedger(kind string) *ledger {
	return &ledger{kind: kind, services: map[string]outcome{}, topics: map[string]outcome{}}
}

func (l *ledger) record(entries map[string]outcome, what, name string, kind outcomeKind, why string) {
	previous, decided := entries[name]
	switch {
	case why == "":
		l.failures = append(l.failures, errorf("%s: the %s %s is %s without saying why or by what", l.kind, what, name, kind))
	case decided && (kind != asCommand || previous.kind != asCommand):
		l.failures = append(l.failures, errorf("%s: the %s %s is both %s (%s) and %s (%s)",
			l.kind, what, name, previous.kind, strings.Join(previous.why, ", "), kind, why))
	}
	entries[name] = outcome{kind: kind, why: append(previous.why, why)}
}

func (l *ledger) service(name string, kind outcomeKind, why string) {
	l.record(l.services, "service", name, kind, why)
}

func (l *ledger) topic(name string, kind outcomeKind, why string) {
	l.record(l.topics, "topic option", name, kind, why)
}

// isTopicOption says a discovery option of this spec type names topics.
func isTopicOption(specType string) bool { return strings.Contains(specType, "-topic") }

// account records what became of every service and topic option core has, and
// fails for one with no outcome or with two. It reads only what the steps
// returned, so that nothing a step forgets to return goes unnoticed. It returns
// the outcomes the documentation lists.
func account(src source, omitted omissions, reserved reservations, dropped map[string]string, derived interactions) (ledgerReport, error) {
	l := newLedger(src.kind)
	for _, service := range sortedKeys(omitted.reasons) {
		l.service(service, asSkipped, omitted.reasons[service])
	}
	for _, c := range derived.capabilities {
		method := "Set" + c.name
		if c.service != nil {
			l.service(c.service.name, asSetter, method)
		}
		if c.command != nil {
			l.topic(c.command.topic.key, asCommand, method)
		}
		if c.report != nil {
			l.topic(c.report.topic.key, asState, c.name)
		}
	}
	for _, a := range derived.actions {
		l.service(a.service, asAction, a.name)
		if a.mqtt != nil {
			l.topic(a.mqtt.topic.key, asCommand, a.name)
		}
	}
	for _, topic := range sortedKeys(reserved.setters) {
		l.topic(topic, asCommand, reserved.setters[topic])
	}
	for _, topic := range sortedKeys(reserved.runtime) {
		l.topic(topic, asRuntime, reserved.runtime[topic])
	}
	for _, topic := range sortedKeys(reserved.skipped) {
		l.topic(topic, asSkipped, reserved.skipped[topic])
	}
	for _, topic := range sortedKeys(dropped) {
		l.topic(topic, asSkipped, dropped[topic])
	}
	if src.domain.MQTT != nil {
		l.unindexed(src)
		l.failures = append(l.failures, unappliedFallbacks(src, derived)...)
	}
	return ledgerReport{services: l.serviceOutcomes(), unusedTopics: l.unusedTopics()}, l.complete(src)
}

// ledgerReport is what the ledger found.
type ledgerReport struct {
	services []ServiceOutcome
	// unusedTopics maps each topic option no method or state reads to why.
	unusedTopics map[string]string
}

func (l *ledger) unusedTopics() map[string]string {
	unused := map[string]string{}
	for name, o := range l.topics {
		if o.kind == asSkipped {
			unused[name] = strings.Join(o.why, "; ")
		}
	}
	return unused
}

func (l *ledger) serviceOutcomes() []ServiceOutcome {
	outcomes := []ServiceOutcome{}
	for _, name := range sortedKeys(l.services) {
		decided := ServiceOutcome{Service: name}
		if o := l.services[name]; o.kind == asSkipped {
			decided.LeftOut = strings.Join(o.why, "; ")
		} else {
			decided.Methods = o.why
		}
		outcomes = append(outcomes, decided)
	}
	return outcomes
}

// unappliedFallbacks fails for each option core's platform reads in place of
// another where no generated setting does so.
func unappliedFallbacks(src source, derived interactions) []error {
	applied := map[string]string{}
	for _, c := range derived.capabilities {
		if c.entity == nil || c.entity.power == nil {
			continue
		}
		for _, setting := range []Setting{c.entity.power.on, c.entity.power.off} {
			keys := setting.Keys()
			for i := range keys[1:] {
				applied[keys[i]] = keys[i+1]
			}
		}
	}
	failures := []error{}
	wired := src.domain.MQTT.Wiring.Fallbacks
	for _, option := range sortedKeys(wired) {
		if applied[option] != wired[option] {
			failures = append(failures, errorf("%s: core reads %s where %s is unset, and nothing generated does",
				src.kind, wired[option], option))
		}
	}
	return failures
}

// unindexed records the topic options the controller and device never see:
// the curated ignored ones and those of other schema variants.
func (l *ledger) unindexed(src source) {
	for _, option := range src.domain.MQTT.Fields {
		if _, indexed := src.config[option.Name]; indexed || !isTopicOption(option.Type) {
			continue
		}
		reason, ignored := src.curation.IgnoredTopics[option.Name]
		if !ignored && len(option.Variants) > 0 && !slices.Contains(option.Variants, defaultVariant) {
			reason = "only in the " + strings.Join(option.Variants, " and ") + " schema, which is not offered yet"
		}
		if reason != "" {
			l.topic(option.Name, asSkipped, reason)
		}
	}
}

// complete fails for every service and topic option without an outcome.
func (l *ledger) complete(src source) error {
	failures := slices.Clone(l.failures)
	for _, service := range sortedKeys(src.services) {
		if _, ok := l.services[service]; !ok {
			failures = append(failures, errorf("the service %s.%s has no method or reason to be left out", l.kind, service))
		}
	}
	if src.domain.MQTT != nil {
		for _, option := range src.domain.MQTT.Fields {
			if _, ok := l.topics[option.Name]; !ok && isTopicOption(option.Type) {
				failures = append(failures, errorf("%s: the topic option %s has no method, state or reason to be left out", l.kind, option.Name))
			}
		}
	}
	return errors.Join(failures...)
}
