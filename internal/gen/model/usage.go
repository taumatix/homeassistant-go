package model

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// usage records which curation entries matched something, so that one which no
// longer matches anything upstream fails instead of being ignored.
type usage map[string]bool

func (u usage) mark(section, key string) { u[section+"\x00"+key] = true }

// lookup returns the entry of a curation map and marks it used.
func lookup[V any](u usage, section string, entries map[string]V, key string) (V, bool) {
	value, ok := entries[key]
	if ok {
		u.mark(section, key)
	}
	return value, ok
}

// listed reports whether a curation list names key, and marks it used.
func listed(u usage, section string, entries []string, key string) bool {
	if !slices.Contains(entries, key) {
		return false
	}
	u.mark(section, key)
	return true
}

func (u usage) unused(section string, keys []string) []error {
	failures := []error{}
	slices.Sort(keys)
	for _, key := range keys {
		if !u[section+"\x00"+key] {
			failures = append(failures, fmt.Errorf("curate %s %q matches nothing upstream: remove or fix it", section, key))
		}
	}
	return failures
}

func keysOf[V any](m map[string]V) []string { return slices.Collect(maps.Keys(m)) }

// checkCurationUsed fails for every curation entry nothing used.
func (b *builder) checkCurationUsed() error {
	c := b.curation
	sections := map[string][]string{
		"Attributes":      keysOf(c.Attributes),
		"PayloadDefaults": keysOf(c.PayloadDefaults),
		"ServiceFields":   keysOf(c.ServiceFields),
		"SkipServices":    keysOf(c.SkipServices),
		"SkipStructs":     keysOf(c.SkipStructs),
		"Retired":         keysOf(c.Retired),
		"IgnoredTopics":   keysOf(c.IgnoredTopics),
		"DeviceGates":     keysOf(c.DeviceGates),
		"DeviceSkip":      slices.Clone(c.DeviceSkip),
	}
	names := keysOf(sections)
	slices.Sort(names)
	failures := []error{}
	for _, section := range names {
		failures = append(failures, b.used.unused(section, sections[section])...)
	}
	return errors.Join(failures...)
}
