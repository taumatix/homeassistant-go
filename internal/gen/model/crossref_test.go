package model_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/internal/gen/curate"
	"github.com/taumatix/homeassistant-go/internal/gen/model"
)

// usageOf is what the package says the library does with one discovery option.
func usageOf(t *testing.T, p *model.Package, key string) string {
	t.Helper()
	i := slices.IndexFunc(p.Config.Fields, func(f model.Field) bool { return f.JSON == key })
	require.GreaterOrEqual(t, i, 0, "no option %s", key)
	return strings.Join(p.Config.Fields[i].Usage, " ")
}

func TestACommandTopicNamesWhoPublishesAndWhoReceives(t *testing.T) {
	usage := usageOf(t, build(t), "speed_command_topic")

	assert.Contains(t, usage, "Entity.SetSpeed publishes to it.")
	assert.Contains(t, usage, "Device.OnSpeedCommand receives what is published to it.")
	assert.Contains(t, usage, "NewDevice defaults it to <base>/speed/set.")
}

func TestAStateTopicNamesWhatItUpdatesAndWhoReports(t *testing.T) {
	p := build(t)

	usage := usageOf(t, p, "speed_state_topic")
	assert.Contains(t, usage, `Over MQTT, Entity reads the "speed" attribute from it.`)
	assert.Contains(t, usage, "Device.ReportTargetSpeed publishes to it.")
	assert.Contains(t, usageOf(t, p, "state_topic"), "Over MQTT, Entity reads the entity state from it.")
}

func TestATemplateSaysWhatSettingItCosts(t *testing.T) {
	p := build(t)

	assert.Contains(t, usageOf(t, p, "mode_command_template"),
		"Only Home Assistant renders templates: with it set, Entity refuses to publish to mode_command_topic.")
	assert.Contains(t, usageOf(t, p, "current_flow_template"),
		"Only Home Assistant renders templates: with it set, Entity skips current_flow_topic when reading state.")
	assert.Contains(t, usageOf(t, p, "value_template"), "every state topic")
}

func TestPayloadsAndSeedsAndAvailabilityAreExplained(t *testing.T) {
	p := build(t)

	assert.Contains(t, usageOf(t, p, "payload_on"), "Entity.TurnOn publishes it.")
	assert.Contains(t, usageOf(t, p, "modes"), `Over MQTT, Entity reports it as the "available_modes" attribute.`)
	assert.Contains(t, usageOf(t, p, "availability_topic"), "NewDevice defaults it to <base>/availability.")
}

func TestAnAttributeSaysWhereMQTTGetsIt(t *testing.T) {
	usage := map[string]string{}
	for _, field := range build(t).Attributes.Fields {
		usage[field.JSON] = strings.Join(field.Usage, " ")
	}

	assert.Equal(t, "Over MQTT it comes from speed_state_topic.", usage["speed"])
	assert.Equal(t, "Over MQTT it comes from the modes option.", usage["available_modes"])
	// Home Assistant gives this one no label, so the type has to say it.
	assert.Contains(t, usage["supported_features"], "A set of Feature flags.")
}

func TestAnOptionTheLibraryLeavesAloneSaysWhy(t *testing.T) {
	domain, services := pump(t)

	p, err := model.Build(domain, services, curate.Domain{
		IgnoredTopics: map[string]string{"current_flow_topic": "carries a document"},
	})
	require.NoError(t, err)

	assert.Contains(t, usageOf(t, p, "current_flow_topic"), "The library does not use it: carries a document.")
}

func TestEveryServiceInTheCatalogHasItsOutcomeOnThePackage(t *testing.T) {
	domain, services := pump(t)
	p, err := model.Build(domain, services, curate.Domain{})
	require.NoError(t, err)

	got := map[string]model.ServiceOutcome{}
	for _, outcome := range p.Services {
		got[outcome.Service] = outcome
	}
	require.Len(t, got, len(services))
	assert.Equal(t, []string{"SetSpeed"}, got["set_speed"].Methods)
	assert.Equal(t, []string{"TurnOn"}, got["turn_on"].Methods)
	assert.Empty(t, got["reload"].Methods)
	assert.Contains(t, got["reload"].LeftOut, "targets no entity")
}

func TestAPackageLinksTheOfficialDocumentation(t *testing.T) {
	assert.Equal(t, []model.Link{
		{Title: "Integration", URL: "https://www.home-assistant.io/integrations/pump/"},
		{Title: "MQTT discovery", URL: "https://www.home-assistant.io/integrations/pump.mqtt/"},
		{Title: "Entity model (developers)", URL: "https://contributors.home-assistant.io/core/entities/pump/"},
	}, build(t).Links)
}

func TestAPageCoreDoesNotPublishIsNotLinked(t *testing.T) {
	domain, services := pump(t)

	p, err := model.Build(domain, services, curate.Domain{
		NoIntegrationPage: "only MQTT documents it",
		NoDeveloperPage:   "not written",
	})
	require.NoError(t, err)

	require.Len(t, p.Links, 1)
	assert.Equal(t, "MQTT discovery", p.Links[0].Title)
	// Nothing else may still point at the missing page.
	assert.NotContains(t, strings.Join(p.Attributes.Doc, " "), "/integrations/pump/")
	assert.NotContains(t, strings.Join(p.Doc, " "), "/integrations/pump/")
}
