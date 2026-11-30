package mqtt

// Home Assistant accepts discovery payloads in short forms: abbreviated option
// names, a "~" topic base and one payload for a whole device. This file reads
// them the way core does, so that configs are only ever stored and handed out
// in their full form. The rules are those of homeassistant/components/mqtt/
// discovery.py and schemas.py at the release pinned in UPSTREAM.md (2026.11.3);
// each function names the one it follows. The tables are generated from core.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/taumatix/homeassistant-go/mqtt/internal/abbreviations"
)

// ErrDiscoveryMigration is returned for a payload that is a migration request,
// {"migrate_discovery": true}: it carries no config. It asks Home Assistant to
// release what was discovered on that topic, so that another topic can
// announce it.
var ErrDiscoveryMigration = errors.New("discovery migration request")

// A discovery payload comes from whoever can publish on the broker, and the
// short forms multiply it: "~" is repeated in every topic using it, and a
// device block is copied into every component. These limits are this library's
// own, far above what integrations announce; Home Assistant sets none.
const (
	// MaxDiscoveryPayloadSize is the largest payload read, in bytes.
	MaxDiscoveryPayloadSize = 1 << 20
	// MaxDiscoveryComponents is the most components of one device payload.
	MaxDiscoveryComponents = 1000
	// MaxDiscoveryExpandedSize is the most one payload may come to in full
	// form, in bytes, over all of its components.
	MaxDiscoveryExpandedSize = 8 << 20
)

// ErrDiscoveryTooLarge is wrapped by the error for a payload past one of the
// limits above.
var ErrDiscoveryTooLarge = errors.New("discovery payload is too large")

// expansion counts what the full form of one payload comes to, so that
// expanding stops before the memory is spent.
type expansion struct{ size int }

// grow accounts for size more bytes.
func (e *expansion) grow(size int) error {
	if size > MaxDiscoveryExpandedSize-e.size {
		return fmt.Errorf("%w: it expands to more than %d bytes", ErrDiscoveryTooLarge, MaxDiscoveryExpandedSize)
	}
	e.size += size
	return nil
}

// The option names the expansion rules refer to, in their full form.
const (
	keyMigrate        = "migrate_discovery"
	keyMigrateShort   = "migr_discvry"
	keyBase           = "~"
	keyAvailability   = "availability"
	keyTopic          = "topic"
	keyDevice         = "device"
	keyOrigin         = "origin"
	keyComponents     = "components"
	keyChildDevices   = "child_devices"
	keyChildDevice    = "child_device"
	keyIdentifiers    = "identifiers"
	keyConnections    = "connections"
	keyName           = "name"
	keyPlatform       = "platform"
	keyUniqueID       = "unique_id"
	discoveryTopicEnd = "topic"
)

// DiscoveryComponent is one component of a device based discovery payload.
type DiscoveryComponent struct {
	// ID is the component's key in the payload. Home Assistant discovers it as
	// "<object_id> <ID>", object_id being the device topic's.
	ID string
	// Platform is the component's platform, such as "light".
	Platform string
	// Config is the component's config in full form, as if it had been
	// announced on its own: with the device, the origin and the shared options.
	// It is nil for a component that names only its platform, which removes it.
	Config json.RawMessage
}

// ExpandDiscoveryConfig returns the full form of a single component discovery
// payload (<prefix>/<component>/[<node_id>/]<object_id>/config): abbreviated
// option names are spelled out, the "~" base is applied to the topics, and a
// lone availability entry or device identifier becomes a list. A payload
// already in full form means the same afterwards.
//
// The domain Config types read the full form only, so pass a payload through
// here before unmarshalling it into one.
//
// It does not validate the options of the component. It rejects what Home
// Assistant ignores before it gets that far: a payload that is not a JSON
// object, or whose origin lacks a name or has options an origin does not have.
// It returns ErrDiscoveryMigration for a migration request. An empty payload,
// which removes a component, has no full form and is an error. A payload past
// MaxDiscoveryPayloadSize or MaxDiscoveryExpandedSize is ErrDiscoveryTooLarge.
func ExpandDiscoveryConfig(payload []byte) ([]byte, error) {
	config, err := discoveryObject(payload)
	if err != nil {
		return nil, err
	}
	// async_discovery_message_received, the component based branch.
	expandAll(config)
	if origin, ok := config[keyOrigin]; ok {
		if err := checkOrigin(origin); err != nil {
			return nil, err
		}
	}
	var full expansion
	if err := applyBase(config, full); err != nil {
		return nil, err
	}
	return full.marshal(config)
}

// marshal renders a config in full form and accounts for it.
func (e *expansion) marshal(config map[string]any) (json.RawMessage, error) {
	rendered, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	return rendered, e.grow(len(rendered))
}

// ExpandDeviceDiscovery splits a device based discovery payload
// (<prefix>/device/[<node_id>/]<object_id>/config) into the configs of its
// components, including those of its child devices, ordered by ID.
//
// It rejects, as a whole, a payload Home Assistant rejects for its layout: one
// without an identified device or a named origin, without components, with a
// root option that is neither shared nor part of the layout (a root "~" is
// one), or with a component that has no known platform, repeats an ID, or
// configures an entity without a unique_id. It does not validate the options
// of the components. It returns ErrDiscoveryMigration for a migration request;
// an empty payload, which removes every component, is an error.
//
// A component that the payload no longer lists is not removed by it: list it
// with only its platform to remove it. A payload past MaxDiscoveryPayloadSize,
// MaxDiscoveryComponents or MaxDiscoveryExpandedSize is ErrDiscoveryTooLarge.
func ExpandDeviceDiscovery(payload []byte) ([]DiscoveryComponent, error) {
	// _parse_device_payload.
	root, err := discoveryObject(payload)
	if err != nil {
		return nil, err
	}
	expandAll(root)
	declared, err := deviceComponents(root)
	if err != nil {
		return nil, fmt.Errorf("invalid device discovery payload: %w", err)
	}
	if len(declared) > MaxDiscoveryComponents {
		return nil, fmt.Errorf("%w: it has %d components, more than %d", ErrDiscoveryTooLarge, len(declared), MaxDiscoveryComponents)
	}
	expanded := make([]DiscoveryComponent, 0, len(declared))
	var full expansion
	for _, id := range slices.Sorted(maps.Keys(declared)) {
		component := declared[id]
		platform := component.config[keyPlatform].(string)
		delete(component.config, keyPlatform)
		result := DiscoveryComponent{ID: id, Platform: platform}
		if len(component.config) > 0 {
			config, err := componentConfig(root, component, full)
			if err != nil {
				return nil, err
			}
			if result.Config, err = full.marshal(config); err != nil {
				return nil, err
			}
		}
		expanded = append(expanded, result)
	}
	return expanded, nil
}

// discoveryObject decodes a payload into an object, keeping numbers as
// written, and takes care of migration requests
// (_async_process_discovery_migration).
func discoveryObject(payload []byte) (map[string]any, error) {
	if len(payload) > MaxDiscoveryPayloadSize {
		return nil, fmt.Errorf("%w: %d bytes, more than %d", ErrDiscoveryTooLarge, len(payload), MaxDiscoveryPayloadSize)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		return nil, fmt.Errorf("discovery payload: %w", err)
	}
	if object == nil {
		return nil, errors.New("discovery payload is not a JSON object")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("discovery payload has data after the object")
	}
	if marker, ok := object[keyMigrateShort]; ok {
		delete(object, keyMigrateShort)
		if truthy(marker) {
			object[keyMigrate] = marker
		}
	}
	// MIGRATE_DISCOVERY_SCHEMA: nothing but the marker, and it is true. Any
	// other payload carrying the key is read as usual.
	if len(object) == 1 && object[keyMigrate] == true {
		return nil, ErrDiscoveryMigration
	}
	return object, nil
}

// truthy is Python's idea of a true JSON value.
func truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case json.Number:
		number, err := v.Float64()
		return err != nil || number != 0
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return true
}

// rename spells out the abbreviated keys of an object. An abbreviation wins
// over the full name (_replace_abbreviations).
func rename(value any, table map[string]string) {
	object, ok := value.(map[string]any)
	if !ok {
		return
	}
	for short, full := range table {
		if v, ok := object[short]; ok {
			delete(object, short)
			object[full] = v
		}
	}
}

// ensureList is the schemas' EnsureList: null is nothing, a list is itself and
// anything else is a list of one.
func ensureList(value any) []any {
	switch v := value.(type) {
	case nil:
		return nil
	case []any:
		return v
	}
	return []any{value}
}

// expandOptions spells out a component's options and those of its
// availability entries (_replace_all_abbreviations with component_only).
func expandOptions(config map[string]any) {
	rename(config, abbreviations.Options)
	availability, ok := config[keyAvailability]
	if !ok {
		return
	}
	for _, entry := range ensureList(availability) {
		rename(entry, abbreviations.Options)
	}
	// The schemas accept one entry without its list; hand out the list. What
	// is not an entry at all is left for validation to report.
	if single, ok := availability.(map[string]any); ok {
		config[keyAvailability] = []any{single}
	}
}

// expandDeviceBlock spells out a device or child device block.
func expandDeviceBlock(value any) {
	rename(value, abbreviations.Device)
	if block, ok := value.(map[string]any); ok {
		if single, ok := block[keyIdentifiers].(string); ok {
			block[keyIdentifiers] = []any{single}
		}
	}
}

// expandAll spells out a whole payload (_replace_all_abbreviations and
// _replace_component_abbreviations).
func expandAll(payload map[string]any) {
	expandOptions(payload)
	rename(payload[keyOrigin], abbreviations.Origin)
	if device, ok := payload[keyDevice]; ok {
		expandDeviceBlock(device)
		if block, ok := device.(map[string]any); ok {
			expandDeviceBlock(block[keyChildDevice])
		}
	}
	for _, entry := range ensureList(payload[keyChildDevices]) {
		child, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		expandDeviceBlock(child)
		expandOptions(child)
		expandComponents(child)
	}
	expandComponents(payload)
}

func expandComponents(payload map[string]any) {
	components, _ := payload[keyComponents].(map[string]any)
	for _, component := range components {
		if config, ok := component.(map[string]any); ok {
			expandOptions(config)
		}
	}
}

// applyBase puts the "~" base into the options named like topics that start or
// end with "~", and into the availability topics (_replace_topic_base). When a
// value does both, core's second rule works on the original value and so only
// the end is replaced. As in core, any key ending in "topic" counts, whether or
// not the component has such an option. full, a copy, is what has been expanded
// so far: each topic made here must still fit before it is made. The caller
// accounts for them again as part of the config it renders.
func applyBase(config map[string]any, full expansion) error {
	value, ok := config[keyBase]
	if !ok {
		return nil
	}
	delete(config, keyBase)
	base := fmt.Sprint(value)
	var failed error
	replace := func(topic string) string {
		prefixed, suffixed := strings.HasPrefix(topic, keyBase), strings.HasSuffix(topic, keyBase)
		if failed != nil || !prefixed && !suffixed {
			return topic
		}
		if failed = full.grow(len(topic) - len(keyBase) + len(base)); failed != nil {
			return topic
		}
		if suffixed {
			return strings.TrimSuffix(topic, keyBase) + base
		}
		return base + strings.TrimPrefix(topic, keyBase)
	}
	for key, option := range config {
		if topic, ok := option.(string); ok && strings.HasSuffix(key, discoveryTopicEnd) {
			config[key] = replace(topic)
		}
	}
	entries, ok := config[keyAvailability].([]any)
	if !ok {
		return failed
	}
	// A device's components may share one availability list; rewrite a copy.
	rewritten := make([]any, len(entries))
	for i, entry := range entries {
		rewritten[i] = entry
		if object, ok := entry.(map[string]any); ok {
			if topic, ok := object[keyTopic].(string); ok {
				object = maps.Clone(object)
				object[keyTopic] = replace(topic)
				rewritten[i] = object
			}
		}
	}
	config[keyAvailability] = rewritten
	return failed
}

// checkOrigin is MQTT_ORIGIN_INFO_SCHEMA, except that it does not judge the
// support URL.
func checkOrigin(value any) error {
	origin, ok := value.(map[string]any)
	if !ok {
		return errors.New("origin is not an object")
	}
	if origin[keyName] == nil {
		return errors.New("origin has no name")
	}
	for key := range origin {
		if key != keyName && key != "sw_version" && key != "support_url" {
			return fmt.Errorf("origin has no option %q", key)
		}
	}
	return nil
}

// declaredComponent is a component as the payload lists it.
type declaredComponent struct {
	config map[string]any
	// child is the block of the child device that lists it, nil for the
	// device's own components.
	child map[string]any
}

// deviceComponents checks the layout of an expanded device payload
// (DEVICE_DISCOVERY_SCHEMA and validate_device_discovery_components) and
// returns its components by ID.
func deviceComponents(root map[string]any) (map[string]declaredComponent, error) {
	for _, key := range slices.Sorted(maps.Keys(root)) {
		switch {
		case key == keyDevice, key == keyOrigin, key == keyComponents, key == keyChildDevices:
		case slices.Contains(abbreviations.SharedOptions, key):
		default:
			return nil, fmt.Errorf("%q is not an option of a device payload", key)
		}
	}
	device, ok := root[keyDevice].(map[string]any)
	if !ok {
		return nil, errors.New("no device")
	}
	if !truthy(device[keyIdentifiers]) && !truthy(device[keyConnections]) {
		return nil, errors.New("the device has neither identifiers nor connections")
	}
	if err := checkOrigin(root[keyOrigin]); err != nil {
		return nil, err
	}
	components, hasComponents := root[keyComponents]
	children, hasChildren := root[keyChildDevices]
	if !hasComponents && !hasChildren {
		return nil, fmt.Errorf("neither %s nor %s", keyComponents, keyChildDevices)
	}
	declared := map[string]declaredComponent{}
	if hasComponents {
		if err := declare(declared, components, nil, abbreviations.SupportedComponents); err != nil {
			return nil, err
		}
	}
	if !hasChildren {
		return declared, nil
	}
	list, ok := children.([]any)
	if !ok {
		return nil, fmt.Errorf("%s is not a list", keyChildDevices)
	}
	taken := map[any]bool{}
	for _, identifier := range ensureList(device[keyIdentifiers]) {
		if name, ok := identifier.(string); ok {
			taken[name] = true
		}
	}
	for _, entry := range list {
		if err := declareChild(declared, entry, taken); err != nil {
			return nil, err
		}
	}
	return declared, nil
}

// declareChild adds the components of one child device
// (_CHILD_DEVICE_DISCOVERY_SCHEMA). taken holds the identifiers in use.
func declareChild(declared map[string]declaredComponent, entry any, taken map[any]bool) error {
	child, ok := entry.(map[string]any)
	if !ok {
		return errors.New("a child device is not an object")
	}
	for key := range child {
		if key != keyIdentifiers && key != keyName && key != keyComponents {
			return fmt.Errorf("a child device has no option %q", key)
		}
	}
	identifiers := ensureList(child[keyIdentifiers])
	if len(identifiers) == 0 {
		return errors.New("a child device has no identifiers")
	}
	for _, identifier := range identifiers {
		name, ok := identifier.(string)
		if !ok || taken[name] {
			return fmt.Errorf("child device identifier %v is not a string of its own", identifier)
		}
		taken[name] = true
	}
	block := map[string]any{keyIdentifiers: identifiers}
	if name, ok := child[keyName]; ok {
		block[keyName] = name
	}
	components, ok := child[keyComponents]
	if !ok {
		return errors.New("a child device has no components")
	}
	return declare(declared, components, block, abbreviations.EntityPlatforms)
}

// declare adds a components object (_COMPONENT_CONFIG_SCHEMA and
// check_unique_id).
func declare(declared map[string]declaredComponent, value any, child map[string]any, platforms map[string]bool) error {
	components, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("%s is not an object", keyComponents)
	}
	for _, id := range slices.Sorted(maps.Keys(components)) {
		config, ok := components[id].(map[string]any)
		if !ok {
			return fmt.Errorf("component %q is not an object", id)
		}
		platform, _ := config[keyPlatform].(string)
		if !platforms[platform] {
			return fmt.Errorf("component %q: platform %q is not accepted here", id, platform)
		}
		if _, identified := config[keyUniqueID]; !identified && len(config) > 1 && abbreviations.EntityPlatforms[platform] {
			return fmt.Errorf("component %q has no unique_id", id)
		}
		if _, ok := declared[id]; ok {
			return fmt.Errorf("component %q is listed twice", id)
		}
		declared[id] = declaredComponent{config: config, child: child}
	}
	return nil
}

// componentConfig completes a component with what the payload says about all
// of them (the device based branch of async_discovery_message_received, and
// _merge_common_device_options).
func componentConfig(root map[string]any, component declaredComponent, full expansion) (map[string]any, error) {
	config := component.config
	device := root[keyDevice].(map[string]any)
	if component.child != nil {
		device = maps.Clone(device)
		device[keyChildDevice] = component.child
	}
	config[keyDevice] = device
	config[keyOrigin] = root[keyOrigin]
	for _, option := range abbreviations.SharedOptions {
		if _, own := config[option]; own {
			continue
		}
		if shared, ok := root[option]; ok {
			config[option] = shared
		}
	}
	return config, applyBase(config, full)
}
