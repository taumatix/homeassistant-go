package spec

import (
	"encoding/json"
)

// ServicesPath is the committed dump of Home Assistant's GET /api/services,
// relative to the repository root.
const ServicesPath = "api/testdata/services.json"

// Services maps domain -> service name -> description.
type Services map[string]map[string]Service

// Service is one service of a domain. The types are local on purpose: the
// generator must not depend on the api package.
type Service struct {
	Fields map[string]ServiceField `json:"fields"`
	// Target is set on services that act on entities.
	Target json.RawMessage `json:"target,omitempty"`
	// Response is set on services that answer with data.
	Response *Response `json:"response,omitempty"`
}

// Response describes the data a service answers with.
type Response struct {
	// Optional says the caller may ignore the data.
	Optional bool `json:"optional"`
}

// ServiceField is the schema of one service data field.
type ServiceField struct {
	Required bool                       `json:"required,omitempty"`
	Selector map[string]json.RawMessage `json:"selector,omitempty"`
	// Fields nests grouped fields (the collapsed advanced_fields group of
	// light.turn_on).
	Fields map[string]ServiceField `json:"fields,omitempty"`
}

// Multiple says the field's selector accepts several values.
func (f ServiceField) Multiple() bool {
	var options struct {
		Multiple bool `json:"multiple"`
	}
	// A selector without options is null or {}.
	if err := json.Unmarshal(f.Selector[f.SelectorKind()], &options); err != nil {
		return false
	}
	return options.Multiple
}

// SelectorKind returns the selector kind of the field ("number", "select",
// "boolean", "text", "state", ...) or "".
func (f ServiceField) SelectorKind() string {
	for kind := range f.Selector {
		return kind
	}
	return ""
}

// FlatFields returns the service fields with grouped fields flattened into the
// top level.
func (s Service) FlatFields() map[string]ServiceField {
	flat := map[string]ServiceField{}
	var walk func(fields map[string]ServiceField)
	walk = func(fields map[string]ServiceField) {
		for key, field := range fields {
			if len(field.Fields) > 0 {
				walk(field.Fields)
				continue
			}
			flat[key] = field
		}
	}
	walk(s.Fields)
	return flat
}

// LoadServices reads a dump of GET /api/services.
func LoadServices(path string) (Services, error) {
	entries := []struct {
		Domain   string             `json:"domain"`
		Services map[string]Service `json:"services"`
	}{}
	if err := readJSON(path, &entries); err != nil {
		return nil, err
	}
	services := Services{}
	for _, entry := range entries {
		services[entry.Domain] = entry.Services
	}
	return services, nil
}
