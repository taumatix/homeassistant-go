package model

import (
	"errors"
	"fmt"
	"go/token"
	"slices"
)

// scope is a set of identifiers that must be unique.
type scope struct {
	name     string
	declared map[string]bool
	failures []error
}

func newScope(name string, taken ...string) *scope {
	s := &scope{name: name, declared: map[string]bool{}}
	s.declare(taken...)
	return s
}

func (s *scope) declare(names ...string) {
	for _, name := range names {
		if s.declared[name] {
			s.failures = append(s.failures, fmt.Errorf("%s declares %s twice", s.name, name))
		}
		s.declared[name] = true
	}
}

// imported are the package names the generated files may import.
var imported = []string{"context", "entity", "ha", "json", "mqtt", "strings"}

// checkIdentifiers refuses a package in which two emitted identifiers collide,
// at package level or among the members of one type.
func (b *builder) checkIdentifiers() error {
	p := b.pkg
	top := newScope("package "+p.Name, imported...)
	top.declare("Domain")
	scopes := []*scope{top}
	structs := slices.Clone(p.Structs)
	for _, s := range []*Struct{p.Attributes, p.Config} {
		if s != nil {
			structs = append(structs, *s)
		}
	}
	for _, s := range structs {
		top.declare(s.Name)
		fields, keys := newScope("type "+s.Name), newScope("the JSON of "+s.Name)
		if s.Name == "Config" {
			fields.declare("IsMQTTDiscoverySchema")
		}
		for _, f := range s.Fields {
			fields.declare(f.Name)
			keys.declare(fmt.Sprintf("%q", f.JSON))
		}
		scopes = append(scopes, fields, keys)
	}
	for _, e := range p.Enums {
		top.declare(e.Name, e.Name+"FromString")
		if e.DeclareUnknown {
			top.declare(e.Name + "Unknown")
		}
		spellings := newScope(e.Name + "FromString")
		for _, v := range e.Values {
			top.declare(v.Name)
			for _, spelling := range v.Spellings {
				spellings.declare(fmt.Sprintf("%q", spelling))
			}
		}
		scopes = append(scopes, spellings)
	}
	if p.Entity != nil {
		scopes = append(scopes, entityScopes(top, p.Entity)...)
	}
	if p.Device != nil {
		scopes = append(scopes, deviceScope(top, p.Device))
	}
	failures := []error{}
	for _, s := range scopes {
		failures = append(failures, s.failures...)
	}
	return errors.Join(failures...)
}

func entityScopes(top *scope, e *Entity) []*scope {
	top.declare("State", "Entity", "Get", "List", "description")
	if e.StateEnum != "" {
		top.declare(e.StateEnum + "Of")
	}
	for _, option := range e.ServiceOptions {
		top.declare(option.Name)
	}
	// The embedded Handle and its methods.
	methods := newScope("type Entity", "Handle", "ID", "State", "Subscribe", "Execute")
	scopes := []*scope{methods}
	for _, m := range e.Methods {
		methods.declare(m.Name)
		params := newScope("the parameters of "+m.Name, append([]string{"ctx", "e", "options"}, imported...)...)
		for _, p := range m.Params {
			params.declare(p.Name)
			if token.IsKeyword(p.Name) {
				params.failures = append(params.failures, fmt.Errorf("the parameter %s of %s is a keyword", p.Name, m.Name))
			}
		}
		scopes = append(scopes, params)
	}
	return scopes
}

func deviceScope(top *scope, d *Device) *scope {
	top.declare("Device", "DeviceOption", "NewDevice", "setDefaultTopics", "WithName", "WithConfig")
	if d.DeviceDetails {
		top.declare("WithDeviceDetails")
	}
	for _, option := range d.Options {
		top.declare(option.Name)
	}
	// The fields, the methods and what the embedded mqtt.Device promotes.
	members := newScope("type Device", "Device", "config", "spec", "Config",
		"ObjectRef", "Report", "ReportAvailability", "Close", "Delete")
	for _, c := range d.Callbacks {
		members.declare(c.Method, c.Member)
	}
	for _, r := range d.Reports {
		members.declare(r.Method)
	}
	return members
}
