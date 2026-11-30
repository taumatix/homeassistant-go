package ha

// Must panics on err and returns v otherwise. It is convenient for chaining
// calls in examples and tools.
func Must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// V returns what p points to, or the zero value when p is nil: the value of an
// optional configuration field.
func V[T any](p *T) T {
	var zero T
	return Or(p, zero)
}

// Or returns what p points to, or fallback when p is nil.
func Or[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

// FirstSet returns the first of the optional strings which is set and not
// empty, or fallback: how Home Assistant reads an option with a stand-in, such
// as a switch's state_on, else its payload_on.
func FirstSet(fallback string, options ...*string) string {
	for _, option := range options {
		if V(option) != "" {
			return *option
		}
	}
	return fallback
}

// Strings converts a list of enum values to the []string of a configuration
// field. A nil list stays an empty, non-nil list: the option was declared.
func Strings[T ~string](values []T) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, string(value))
	}
	return out
}

// P returns a pointer to v. It is convenient for filling the many optional
// pointer fields of the generated configuration structs.
func P[T any](v T) *T {
	return &v
}
