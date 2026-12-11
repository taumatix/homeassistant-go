package model

import (
	"encoding/json"
	"fmt"
	"math/bits"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
)

// featureType is the Go type of a domain's supported-feature flags.
const featureType = "Feature"

// stateValueType is the enum of the values of the entity state. "State" itself
// is the snapshot type.
const stateValueType = "StateValue"

// localName drops the domain's prefix from a core class name, since the package
// already says the domain: "ClimateEntityCapabilities" ->
// "EntityCapabilities".
func (b *builder) localName(class string) string {
	if len(class) > len(b.typeName) && strings.EqualFold(class[:len(b.typeName)], b.typeName) {
		class = class[len(b.typeName):]
	}
	if class == "State" {
		return stateValueType
	}
	return class
}

// typeName is the Go name of a core class: its local name, unless a service
// option needs that identifier (todo.Item sets "item"), when it keeps core's.
func (b *builder) typeNameOf(class string) string {
	local := b.localName(class)
	for _, service := range b.services {
		for key := range service.FlatFields() {
			if camelCase(key) == local {
				return class
			}
		}
	}
	return local
}

// buildEnums declares the enums core declares, then those only core's
// translations describe.
func (b *builder) buildEnums() error {
	entity := b.domain.Entity
	if entity == nil {
		return nil
	}
	for _, declared := range entity.Enums {
		name := b.typeNameOf(declared.Name)
		if declared.Flags {
			name = featureType
		}
		if b.declared[name] {
			return fmt.Errorf("two enums are named %s", name)
		}
		enum, err := b.coreEnum(name, declared.Name, declared.Flags)
		if err != nil {
			return err
		}
		for _, member := range declared.Members {
			if err := addMember(&enum, declared.Name, member.Name, member.Value); err != nil {
				return err
			}
		}
		retired, _ := lookup(b.used, "Retired", b.curation.Retired, declared.Name)
		for _, member := range retired {
			if err := addRetired(&enum, declared.Name, member); err != nil {
				return err
			}
		}
		b.enumNames[declared.Name] = name
		b.addEnum(enum)
	}
	b.vocabularies()
	slices.SortFunc(b.pkg.Enums, func(a, b Enum) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

func (b *builder) addEnum(enum Enum) {
	b.declared[enum.Name] = true
	b.pkg.Enums = append(b.pkg.Enums, enum)
}

func (b *builder) coreEnum(name, class string, flags bool) (Enum, error) {
	enum := Enum{Name: name, Flags: flags, DeclareUnknown: true}
	if flags {
		enum.Doc = []string{fmt.Sprintf("%s is a set of %s supported features, with the values of core's %s:", name, b.kind, class),
			"the supported_features attribute decodes into it."}
	} else {
		enum.Doc = []string{fmt.Sprintf("%s is core's %s.", name, class)}
	}
	return enum, nil
}

// addMember appends a member of a core enum.
func addMember(enum *Enum, class, member string, raw json.RawMessage) error {
	value := EnumValue{Name: enum.Name + camelCase(member)}
	if enum.Flags {
		var flag uint64
		if err := json.Unmarshal(raw, &flag); err != nil {
			return fmt.Errorf("%s.%s: %w", class, member, err)
		}
		if bits.OnesCount64(flag) != 1 {
			return fmt.Errorf("%s.%s is %d, which is not a single bit", class, member, flag)
		}
		value.Bit = bits.TrailingZeros64(flag)
		value.Wire = strings.ToLower(member)
	} else if err := json.Unmarshal(raw, &value.Wire); err != nil {
		return fmt.Errorf("%s.%s: %w", class, member, err)
	}
	if strings.EqualFold(member, "unknown") {
		enum.DeclareUnknown = false
	}
	value.Spellings = spellings(value.Wire, member, class+"."+member)
	enum.Values = append(enum.Values, value)
	return nil
}

// addRetired keeps a member core has removed, and says so on the type.
func addRetired(enum *Enum, class string, member curate.RetiredMember) error {
	for _, v := range enum.Values {
		if v.Wire == member.Value {
			return fmt.Errorf("curate Retired: core still declares %s.%s: remove the entry", class, member.Name)
		}
	}
	raw, err := json.Marshal(member.Value)
	if err != nil {
		return err
	}
	if err := addMember(enum, class, member.Name, raw); err != nil {
		return err
	}
	enum.Doc = append(enum.Doc, fmt.Sprintf("Core removed %s in %s; older servers still send it, so it is kept.",
		enum.Name+camelCase(member.Name), member.Since))
	return nil
}

func spellings(all ...string) []string {
	unique := []string{}
	for _, s := range all {
		if !slices.Contains(unique, s) {
			unique = append(unique, s)
		}
	}
	return unique
}

// yieldToOptions returns the enums, sorted by name, with every vocabulary
// renamed whose name a service option needs (media_player.Repeat sets
// "repeat"): the option function keeps the name. A vocabulary which types a
// method cannot move, and the collision is then reported.
func yieldToOptions(enums []Enum, options []ServiceOption, capabilities []capability) []Enum {
	yielded := slices.Clone(enums)
	for i, enum := range yielded {
		taken := slices.ContainsFunc(options, func(o ServiceOption) bool { return o.Name == enum.Name })
		typed := slices.ContainsFunc(capabilities, func(c capability) bool { return c.valueType.Name == enum.Name })
		if enum.Open && taken && !typed {
			yielded[i] = renamed(enum, enum.Name+"Value")
		}
	}
	slices.SortFunc(yielded, func(a, b Enum) int { return strings.Compare(a.Name, b.Name) })
	return yielded
}

// renamed returns the enum under another name, which its values and its
// documentation start with.
func renamed(enum Enum, name string) Enum {
	enum.Values = slices.Clone(enum.Values)
	for i := range enum.Values {
		enum.Values[i].Name = name + strings.TrimPrefix(enum.Values[i].Name, enum.Name)
	}
	enum.Doc = slices.Clone(enum.Doc)
	enum.Doc[0] = name + strings.TrimPrefix(enum.Doc[0], enum.Name)
	enum.Name = name
	return enum
}

// vocabularies declares an enum for the values core translates of a text
// attribute, and of the state when core has no enum for it. They are open:
// integrations add values of their own. A single translated value is no
// vocabulary, and an enum core declares under the name wins.
func (b *builder) vocabularies() {
	for _, attribute := range b.domain.Entity.Attributes {
		name := camelCase(attribute.Name)
		if attribute.Type == "string" {
			b.vocabulary(name, "the "+attribute.Name+" attribute", attribute.Values)
		}
	}
	state := b.domain.Entity.State
	if state.Enum == "" && !state.OnOff {
		b.vocabulary(stateValueType, "the entity state", state.Values)
	}
}

func (b *builder) vocabulary(name, what string, values []string) {
	if len(values) < 2 || b.declared[name] {
		return
	}
	enum := Enum{
		Name: name, DeclareUnknown: !slices.Contains(values, "unknown"), Open: true,
		Doc: []string{
			fmt.Sprintf("%s lists the built-in values of %s, as Home Assistant translates them.", name, what),
			"Integrations may use others, which are kept as they are.",
		},
	}
	seen := map[string]bool{}
	for _, wire := range values {
		identifier := name + camelCase(wire)
		if seen[identifier] {
			continue
		}
		seen[identifier] = true
		enum.Values = append(enum.Values, EnumValue{Name: identifier, Wire: wire, Spellings: []string{wire}})
	}
	b.addEnum(enum)
}
