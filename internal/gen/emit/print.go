package emit

import (
	"fmt"
	"strconv"
	"strings"
	"text/template"

	"github.com/taumatix/homeassistant-go/internal/gen/model"
)

// printers spell the model's decisions in Go.
var printers = template.FuncMap{
	"comment":        func(lines ...string) string { return comment(lines...) },
	"commentLines":   func(lines []string) string { return comment(lines...) },
	"fieldDoc":       fieldDoc,
	"described":      described,
	"quote":          strconv.Quote,
	"quoteAll":       quoteAll,
	"payload":        payload,
	"decoder":        decoder,
	"parser":         payloadParser,
	"value":          value,
	"setting":        setting,
	"isSet":          isSet,
	"isUnset":        isUnset,
	"defaultTopic":   defaultTopic,
	"reportPayload":  reportPayload,
	"signatureOf":    signature,
	"optionArgument": optionArgument,
	"transports":     transports,
}

// transports names the clients that reach a package's entities: MQTT only
// discovers the domains that have an MQTT integration.
func transports(p *model.Package) string {
	if p.Config == nil {
		return "HTTP (api.Client)"
	}
	return "HTTP (api.Client) or MQTT (mqtt.Client)"
}

// commentWidth is the column comments are wrapped at.
const commentWidth = 78

// comment renders lines as a comment, wrapping the long ones. An empty line
// separates paragraphs.
func comment(lines ...string) string {
	out := []string{}
	for _, line := range lines {
		words := strings.Fields(line)
		if len(words) == 0 {
			out = append(out, "//")
			continue
		}
		current := "//"
		for _, word := range words {
			if current != "//" && len(current)+1+len(word) > commentWidth {
				out = append(out, current)
				current = "//"
			}
			current += " " + word
		}
		out = append(out, current)
	}
	return strings.Join(out, "\n")
}

// described appends to a field's description what the library does with it.
func described(doc string, usage []string) string {
	return strings.Join(append([]string{doc}, usage...), " ")
}

// fieldDoc documents a struct field or constant.
func fieldDoc(name, doc, fallback string) string {
	text := name
	if doc != "" {
		text += " " + doc
	}
	if fallback == "" {
		return comment(text)
	}
	return comment(text, "", "Default: "+fallback)
}

func quoteAll(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = strconv.Quote(v)
	}
	return strings.Join(quoted, ", ")
}

// encoded is the MQTT payload of a variable holding a value of this kind.
func encoded(name string, kind model.ValueKind) string {
	switch kind {
	case model.ValueEnum:
		return "string(" + name + ")"
	case model.ValueNumber:
		return "entity.FormatNumber(" + name + ")"
	}
	return name
}

func payload(p model.Payload) string {
	if p.Param == "" {
		return strconv.Quote(p.Literal)
	}
	return encoded(p.Param, p.Value)
}

var decoderNames = map[model.DecoderKind]string{
	model.DecodeEnumState:       "EnumState",
	model.DecodeRawState:        "RawState",
	model.DecodeLowerState:      "LowerState",
	model.DecodePowerState:      "PowerState",
	model.DecodeNumber:          "Number",
	model.DecodeInteger:         "Integer",
	model.DecodeRequiredNumber:  "RequiredNumber",
	model.DecodeRequiredInteger: "RequiredInteger",
	model.DecodeText:            "Text",
	model.DecodeRequiredText:    "RequiredText",
}

func decoder(d model.Decoder) string {
	arguments := ""
	switch {
	case d.Power != nil:
		arguments = statePayload(d.Power.On) + ", " + statePayload(d.Power.Off)
	case d.Attribute != "":
		arguments = strconv.Quote(d.Attribute)
	}
	return "entity." + decoderNames[d.Kind] + "(" + arguments + ")"
}

// value reads a config field of the variable config as a plain value.
func value(config string, ref model.ConfigRef) string {
	if ref.Type.Optional {
		return "ha.V(" + config + "." + ref.Field + ")"
	}
	return config + "." + ref.Field
}

// statePayload declares what a state topic says to the transport.
func statePayload(s model.Setting) string {
	return fmt.Sprintf("entity.Payload{Keys: []string{%s}, Default: %q}", quoteAll(s.Keys()), s.Default)
}

// setting reads a config option with a default.
func setting(config string, s model.Setting) string {
	switch {
	case s.Ref == nil:
		return strconv.Quote(s.Default)
	case len(s.Fallbacks) == 0:
		return fmt.Sprintf("ha.Or(%s.%s, %q)", config, s.Ref.Field, s.Default)
	}
	options := []string{config + "." + s.Ref.Field}
	for _, fallback := range s.Fallbacks {
		options = append(options, config+"."+fallback.Ref.Field)
	}
	return fmt.Sprintf("ha.FirstSet(%q, %s)", s.Default, strings.Join(options, ", "))
}

// payloadParser is the function parsing a command payload.
func payloadParser(c model.Callback) string {
	switch c.Parse {
	case model.ValueNumber:
		return "mqtt.ParseNumber"
	case model.ValueEnum:
		return "mqtt.ParseEnum(" + c.Value.Type.Name + "FromString)"
	case model.ValueBool:
		return "mqtt.ParsePower(" + setting("c", c.On) + ", " + setting("c", c.Off) + ")"
	}
	return "mqtt.ParseText"
}

func isSet(ref model.ConfigRef) string { return "config." + ref.Field + " != nil" }

func isUnset(ref model.ConfigRef) string {
	if ref.Type.Optional || ref.Type.Slice || ref.Type.Map {
		return "config." + ref.Field + " == nil"
	}
	return "config." + ref.Field + ` == ""`
}

func defaultTopic(t model.DefaultTopic) string {
	topic := "base + " + strconv.Quote("/"+t.Suffix)
	if t.Field.Type.Optional {
		topic = "ha.P(" + topic + ")"
	}
	return fmt.Sprintf("mqtt.SetDefault(&config.%s, %s)", t.Field.Field, topic)
}

func reportPayload(r model.Report) string {
	if r.Value == model.ValueBool {
		return "mqtt.OnOff(" + r.Param.Name + ", " + setting("d.config", r.On) + ", " + setting("d.config", r.Off) + ")"
	}
	return encoded(r.Param.Name, r.Value)
}

// signature lists parameters, joining neighbours of one type.
func signature(params []model.Param) string {
	parts := []string{}
	for i, p := range params {
		if i+1 < len(params) && params[i+1].Type == p.Type {
			parts = append(parts, p.Name)
			continue
		}
		parts = append(parts, p.Name+" "+p.Type.String())
	}
	return strings.Join(parts, ", ")
}

// optionArgument is the value a device option assigns to its i-th field.
func optionArgument(o model.Option, i int) string {
	if o.Strings {
		return "ha.Strings(" + o.Params[0].Name + ")"
	}
	return "ha.P(" + o.Params[i].Name + ")"
}
