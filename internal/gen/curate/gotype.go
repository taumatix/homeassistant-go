package curate

// Type is a Go type: a named type, optionally in a slice or a map keyed by
// string (or a slice of such maps), optionally behind a pointer.
type Type struct {
	// Package qualifies Name: SharedPackage for the root package ha, "" for
	// builtins and types of the domain's own package.
	Package string
	Name    string
	Slice   bool
	Map     bool
	// Optional makes the type a pointer: the value may be absent.
	Optional bool
}

// SharedPackage is the root package, holding the shared wire types.
const SharedPackage = "ha"

// The types curation builds on. Local names a type of the domain's package.
var (
	String = Type{Name: "string"}
	Int    = Type{Name: "int"}
	Float  = Type{Name: "float64"}
	Bool   = Type{Name: "bool"}
	Any    = Type{Name: "any"}
)

// Local is a type declared in the domain's own package.
func Local(name string) Type { return Type{Name: name} }

// Shared is a type of the root package.
func Shared(name string) Type { return Type{Package: SharedPackage, Name: name} }

// List returns a slice of t.
func (t Type) List() Type {
	t.Slice = true
	return t
}

// Dict returns a map from string to t.
func (t Type) Dict() Type {
	t.Map = true
	return t
}

// Opt returns a pointer to t.
func (t Type) Opt() Type {
	t.Optional = true
	return t
}

// IsZero reports that no type is named.
func (t Type) IsZero() bool { return t.Name == "" }

var builtins = map[string]bool{"string": true, "int": true, "float64": true, "bool": true, "any": true, "uint64": true}

// IsBuiltin reports that Name is a predeclared type.
func (t Type) IsBuiltin() bool { return t.Package == "" && builtins[t.Name] }

// String renders the type as Go source.
func (t Type) String() string {
	s := t.Name
	if t.Package != "" {
		s = t.Package + "." + s
	}
	if t.Map {
		s = "map[string]" + s
	}
	if t.Slice {
		s = "[]" + s
	}
	if t.Optional {
		s = "*" + s
	}
	return s
}
