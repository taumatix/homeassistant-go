package entity

import "strconv"

// Command is one thing an entity can be told to do, described for both
// transports: HTTP calls Service, MQTT performs Publishes. A command a
// transport cannot carry leaves its part empty.
type Command struct {
	// Name names the command in error messages.
	Name string
	// Service is the Home Assistant service of the entity's domain to call,
	// "" when there is none.
	Service string
	// Data is the service data besides entity_id.
	Data Data
	// Publishes are the MQTT messages, sent in order. None means the command
	// does not exist over MQTT.
	Publishes []Publish
}

// Data is the payload of a service call.
type Data map[string]any

// ServiceOption sets an optional service data field of a command.
type ServiceOption func(Data)

// Apply sets every option on the data and returns it, allocating if needed.
func (d Data) Apply(options []ServiceOption) Data {
	if d == nil {
		d = Data{}
	}
	for _, option := range options {
		option(d)
	}
	return d
}

// Publish is one MQTT command message, resolved against the entity's discovery
// config: TopicKey, TemplateKey and PayloadKey are names of config options.
type Publish struct {
	// Name names the message in error messages; empty means the command's name.
	Name string
	// TopicKey names the option holding the topic.
	TopicKey string
	// TemplateKey names the command template option, "" when the domain has
	// none. A configured template cannot be rendered outside Home Assistant,
	// so the command is refused.
	TemplateKey string
	// Payload is sent as is, unless PayloadKey is configured.
	Payload string
	// PayloadKey names the option that overrides Payload, "" when fixed.
	PayloadKey string
}

// FormatNumber renders a number as an MQTT command payload.
func FormatNumber(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }
