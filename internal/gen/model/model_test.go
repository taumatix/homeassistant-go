package model_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
	"github.com/taumatix/homeassistant-go/internal/gen/emit"
	"github.com/taumatix/homeassistant-go/internal/gen/model"
	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// pump is a domain core does not have, shaped like most of those it does:
// on and off, a number and a text set on topics of their own, and a reading.
func pump(t *testing.T) (spec.Domain, map[string]spec.Service) {
	t.Helper()
	loaded, err := spec.Load(filepath.Join("testdata", "pump"))
	require.NoError(t, err)
	services, err := spec.LoadServices(filepath.Join("testdata", "pump", "services.json"))
	require.NoError(t, err)
	return loaded.Domains[0], services["pump"]
}

func build(t *testing.T) *model.Package {
	t.Helper()
	domain, services := pump(t)
	built, err := model.Build(domain, services, curate.Domain{})
	require.NoError(t, err, "a standard domain needs no curation")
	return built
}

func method(t *testing.T, p *model.Package, name string) model.Method {
	t.Helper()
	i := slices.IndexFunc(p.Entity.Methods, func(m model.Method) bool { return m.Name == name })
	require.GreaterOrEqual(t, i, 0, "no method %s", name)
	return p.Entity.Methods[i]
}

func TestAStandardDomainGeneratesAPackageThatCompiles(t *testing.T) {
	domain, services := pump(t)
	built, err := model.BuildAll(&spec.Spec{Domains: []spec.Domain{domain}},
		spec.Services{"pump": services}, map[string]curate.Domain{}, nil)
	require.NoError(t, err)
	rendered, err := emit.Render(built, spec.Icons{}, spec.Discovery{})
	require.NoError(t, err)

	// The overlay adds the package to the module without writing into it.
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	temporary := t.TempDir()
	overlay := map[string]string{}
	for _, name := range []string{"types.go", "config.go", "entity.go", "device.go"} {
		content, ok := rendered["domains/pump/"+name]
		require.True(t, ok, "%s was not generated", name)
		file := filepath.Join(temporary, name)
		require.NoError(t, os.WriteFile(file, content, 0o600))
		overlay[filepath.Join(root, "domains", "pump", name)] = file
	}
	encoded, err := json.Marshal(map[string]any{"Replace": overlay})
	require.NoError(t, err)
	overlayFile := filepath.Join(temporary, "overlay.json")
	require.NoError(t, os.WriteFile(overlayFile, encoded, 0o600))

	// build, not vet: vet cannot enter a directory only the overlay has.
	command := exec.CommandContext(t.Context(), "go", "build", "-overlay", overlayFile, "./domains/pump")
	command.Dir = root
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
}

func TestPowerComesFromTheCommandTopicAndTheSchemaDefaults(t *testing.T) {
	on := method(t, build(t), "TurnOn")

	require.Len(t, on.Publishes, 1)
	assert.Equal(t, "command_topic", on.Publishes[0].TopicKey)
	assert.Equal(t, "payload_on", on.Publishes[0].PayloadKey)
	assert.Equal(t, "ON", on.Publishes[0].Payload.Literal)
}

func TestASettingServiceBindsItsTopicTemplateAndType(t *testing.T) {
	p := build(t)

	speed := method(t, p, "SetSpeed")
	assert.Equal(t, []model.Param{{Name: "speed", Type: curate.Float}}, speed.Params)
	assert.Equal(t, "speed_command_topic", speed.Publishes[0].TopicKey)
	assert.Equal(t, []model.DataEntry{{Key: "speed", Param: "speed"}}, speed.Data)
	assert.Contains(t, speed.Doc, "Sets the speed of a pump.")
	// The translated values type the parameter, as an open vocabulary.
	mode := method(t, p, "SetMode")
	assert.Equal(t, curate.Local("Mode"), mode.Params[0].Type)
	assert.Equal(t, "mode_command_template", mode.Publishes[0].TemplateKey)
}

func TestStateTopicsDecodeIntoTheAttributesCoreUpdates(t *testing.T) {
	decoded := map[string]model.Decoder{}
	for _, topic := range build(t).Entity.Description.Topics {
		decoded[topic.TopicKey] = *topic.Decoder
	}

	assert.Equal(t, model.DecodePowerState, decoded["state_topic"].Kind)
	assert.Equal(t, "current_flow", decoded["current_flow_topic"].Attribute)
	assert.Equal(t, "mode", decoded["mode_state_topic"].Attribute)
	// The wire key, not the property core's code updates.
	assert.Equal(t, "speed", decoded["speed_state_topic"].Attribute)
}

func TestSeedsComeFromThePlatform(t *testing.T) {
	assert.Contains(t, build(t).Entity.Description.Seeds,
		model.Seed{ConfigKey: "modes", Attribute: "available_modes", Type: model.SeedTextList})
}

func TestServicesAMethodCannotOfferAreNamedInThePackageDoc(t *testing.T) {
	p := build(t)

	doc := strings.Join(p.Doc, "\n")
	assert.Contains(t, doc, "pump.get_history, which only answer with data")
	assert.Contains(t, doc, "pump.reload, which target no entity")
	// A service with no MQTT meaning still has a method, for HTTP.
	assert.Empty(t, method(t, p, "Prime").Publishes)
}

func TestFlagsTakeTheirBitFromTheIntFlagValue(t *testing.T) {
	for _, enum := range build(t).Enums {
		if enum.Name == "Feature" {
			assert.Equal(t, 0, enum.Values[0].Bit)
			assert.Equal(t, 2, enum.Values[1].Bit)
			return
		}
	}
	t.Fatal("no Feature flags")
}

func option(domain *spec.Domain, name string) *spec.Option {
	for i := range domain.MQTT.Fields {
		if domain.MQTT.Fields[i].Name == name {
			return &domain.MQTT.Fields[i]
		}
	}
	return nil
}

// Each change takes away a fact, and the build must ask for the decision which
// replaces it, naming what is missing.
func TestADecisionIsAskedForOnlyWhereInformationIsMissing(t *testing.T) {
	cases := map[string]struct {
		change func(domain *spec.Domain, services map[string]spec.Service)
		asks   string
	}{
		"a payload without a default": {
			func(d *spec.Domain, _ map[string]spec.Service) { option(d, "payload_on").Default = nil },
			"no default for payload_on",
		},
		"an attribute core does not annotate": {
			func(d *spec.Domain, _ map[string]spec.Service) {
				d.Entity.Attributes[1].Type, d.Entity.Attributes[1].Unresolved = "", "no annotated property found"
			},
			"curate Attributes",
		},
		"a selector without a value type": {
			func(_ *spec.Domain, s map[string]spec.Service) {
				s["prime"].Fields["seconds"] = spec.ServiceField{Selector: map[string]json.RawMessage{"media": nil}}
			},
			"add a ServiceFields entry",
		},
		"a command topic nothing names": {
			func(d *spec.Domain, s map[string]spec.Service) {
				delete(s, "turn_on")
				delete(s, "turn_off")
			},
			"command_topic has no use",
		},
		"a state topic updating nothing known": {
			func(d *spec.Domain, _ map[string]spec.Service) {
				d.MQTT.Wiring.Subscriptions["current_flow_topic"] = nil
				option(d, "current_flow_topic").Name = "pressure_topic"
			},
			"pressure_topic: core does not say which attribute",
		},
		"a structure holding a Python object": {
			func(d *spec.Domain, _ map[string]spec.Service) {
				d.Entity.Structs = []spec.Struct{{Name: "PumpResult", NotOnTheWire: "data: bytes"}}
			},
			"add it to curate SkipStructs",
		},
		"a spec type the generator does not know": {
			func(d *spec.Domain, _ map[string]spec.Service) { option(d, "name").Type = "complex" },
			`the spec type "complex" has no Go type`,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			domain, services := pump(t)
			c.change(&domain, services)

			_, err := model.Build(domain, services, curate.Domain{})

			assert.ErrorContains(t, err, c.asks)
		})
	}
}

// oscillating adds what core's fan oscillation looks like: a boolean set over
// a command topic whose two payloads the config chooses.
func oscillating(t *testing.T) (spec.Domain, map[string]spec.Service) {
	t.Helper()
	domain, services := pump(t)
	domain.Entity.Attributes = append(domain.Entity.Attributes,
		spec.Attribute{Name: "oscillating", Property: "oscillating", Type: "bool", Nullable: true})
	domain.MQTT.Fields = append(domain.MQTT.Fields,
		spec.Option{Name: "oscillating_command_topic", Type: "publish-topic"},
		spec.Option{Name: "oscillating_state_topic", Type: "subscribe-topic"})
	domain.MQTT.Wiring.Subscriptions["oscillating_state_topic"] = []string{"oscillating"}
	services["set_oscillating"] = spec.Service{
		Fields: map[string]spec.ServiceField{
			"oscillating": {Required: true, Selector: map[string]json.RawMessage{"boolean": nil}},
		},
		Target: services["turn_on"].Target,
	}
	return domain, services
}

func TestASettingServiceNoSetterCanOfferIsNotDroppedSilently(t *testing.T) {
	domain, services := oscillating(t)

	_, err := model.Build(domain, services, curate.Domain{})

	assert.ErrorContains(t, err, "set_oscillating")
	assert.ErrorContains(t, err, "SkipServices")
}

func TestASkippedBooleanSetterLeavesItsStateTopicAsText(t *testing.T) {
	domain, services := oscillating(t)

	p, err := model.Build(domain, services, curate.Domain{
		SkipServices: map[string]string{"set_oscillating": "no setter can choose between the payloads"},
	})
	require.NoError(t, err)

	assert.Equal(t, -1, slices.IndexFunc(p.Entity.Methods, func(m model.Method) bool {
		return strings.Contains(m.Name, "Oscillating")
	}))
	assert.True(t, slices.ContainsFunc(p.Entity.Description.Topics, func(topic model.StateTopic) bool {
		return topic.TopicKey == "oscillating_state_topic" && topic.Decoder == nil
	}))
}

func TestACuratedServiceFieldCoreNowTypesFails(t *testing.T) {
	domain, services := pump(t)

	_, err := model.Build(domain, services, curate.Domain{ServiceFields: map[string]curate.Field{
		"prime.seconds": {Type: curate.String, Reason: "written before the selector was known"},
	}})

	assert.ErrorContains(t, err, "prime.seconds")
	assert.ErrorContains(t, err, "remove the curated type")
}

func TestATopicOptionNoRuleUnderstandsFails(t *testing.T) {
	domain, services := pump(t)
	domain.MQTT.Fields = append(domain.MQTT.Fields,
		spec.Option{Name: "zone_command_topics", Type: "list[publish-topic]"})

	_, err := model.Build(domain, services, curate.Domain{})

	assert.ErrorContains(t, err, "zone_command_topics")
	assert.ErrorContains(t, err, "no method, state or reason")
}

func TestAStatePayloadFallsBackAsThePlatformDoes(t *testing.T) {
	domain, services := pump(t)
	domain.MQTT.Fields = append(domain.MQTT.Fields,
		spec.Option{Name: "state_on", Type: "string"}, spec.Option{Name: "state_off", Type: "string"})
	domain.MQTT.Wiring.Fallbacks = map[string]string{"state_on": "payload_on", "state_off": "payload_off"}

	p, err := model.Build(domain, services, curate.Domain{})
	require.NoError(t, err)

	i := slices.IndexFunc(p.Device.Reports, func(r model.Report) bool { return r.Method == "ReportState" })
	require.GreaterOrEqual(t, i, 0)
	on := p.Device.Reports[i].On
	assert.Equal(t, "state_on", on.Key)
	assert.Equal(t, "ON", on.Default)
	require.Len(t, on.Fallbacks, 1)
	assert.Equal(t, "payload_on", on.Fallbacks[0].Key)
}

func TestAFallbackNothingAppliesFails(t *testing.T) {
	domain, services := pump(t)
	domain.MQTT.Wiring.Fallbacks = map[string]string{"mode_command_template": "current_flow_template"}

	_, err := model.Build(domain, services, curate.Domain{})

	assert.ErrorContains(t, err, "mode_command_template")
	assert.ErrorContains(t, err, "current_flow_template")
}

func TestADomainWithoutServicesNeedsTheReason(t *testing.T) {
	domain, _ := pump(t)

	_, err := model.Build(domain, nil, curate.Domain{})

	assert.ErrorContains(t, err, "NoServices")
}

func TestCurationWhichMatchesNothingFails(t *testing.T) {
	domain, services := pump(t)

	_, err := model.Build(domain, services, curate.Domain{PayloadDefaults: map[string]string{"payload_open": "OPEN"}})

	assert.ErrorContains(t, err, `PayloadDefaults "payload_open" matches nothing`)
}

func TestCurationCoreNowCoversFails(t *testing.T) {
	domain, services := pump(t)

	_, err := model.Build(domain, services, curate.Domain{PayloadDefaults: map[string]string{"payload_on": "ON"}})

	assert.ErrorContains(t, err, "remove the entry")
}

func TestACurationForADomainCoreDroppedFails(t *testing.T) {
	domain, services := pump(t)

	_, err := model.BuildAll(&spec.Spec{Domains: []spec.Domain{domain}}, spec.Services{"pump": services},
		map[string]curate.Domain{"gone": {}}, nil)

	assert.ErrorContains(t, err, "gone is listed in curate")
}
