package curate

import "maps"

// Rules that hold across domains and that core has no declaration for.

// SelectorTypes types a service data field by the kind of its selector in the
// service catalog: the selectors are frontend widgets, so core states no value
// type for them. A selector kind that is not here needs a ServiceFields entry.
// A selector allowing several values makes a slice.
var SelectorTypes = map[string]Type{
	"area":       String,
	"boolean":    Bool,
	"color_rgb":  Int.List(),
	"color_temp": Float,
	"date":       String,
	"datetime":   String,
	"entity":     String,
	"number":     Float,
	"select":     String,
	"state":      String,
	"text":       String,
	"time":       String,
}

// merged combines maps.
func merged[V any](parts ...map[string]V) map[string]V {
	all := map[string]V{}
	for _, part := range parts {
		maps.Copy(all, part)
	}
	return all
}
