//go:build integration

package ha_test

import (
	"context"
	"github.com/taumatix/homeassistant-go/domains/alarmcontrolpanel"
	"github.com/taumatix/homeassistant-go/domains/binarysensor"
	"github.com/taumatix/homeassistant-go/domains/button"
	"github.com/taumatix/homeassistant-go/domains/camera"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/domains/cover"
	"github.com/taumatix/homeassistant-go/domains/date"
	"github.com/taumatix/homeassistant-go/domains/datetime"
	"github.com/taumatix/homeassistant-go/domains/devicetracker"
	"github.com/taumatix/homeassistant-go/domains/event"
	"github.com/taumatix/homeassistant-go/domains/fan"
	"github.com/taumatix/homeassistant-go/domains/humidifier"
	"github.com/taumatix/homeassistant-go/domains/image"
	"github.com/taumatix/homeassistant-go/domains/infrared"
	"github.com/taumatix/homeassistant-go/domains/lawnmower"
	"github.com/taumatix/homeassistant-go/domains/light"
	"github.com/taumatix/homeassistant-go/domains/lock"
	"github.com/taumatix/homeassistant-go/domains/notify"
	"github.com/taumatix/homeassistant-go/domains/number"
	"github.com/taumatix/homeassistant-go/domains/scene"
	"github.com/taumatix/homeassistant-go/domains/selects"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/domains/siren"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/domains/text"
	hatime "github.com/taumatix/homeassistant-go/domains/time"
	"github.com/taumatix/homeassistant-go/domains/update"
	"github.com/taumatix/homeassistant-go/domains/vacuum"
	"github.com/taumatix/homeassistant-go/domains/valve"
	"github.com/taumatix/homeassistant-go/domains/waterheater"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type deleter interface{ Delete(context.Context) error }

func wrap[D deleter](d D, err error) (deleter, error) { return d, err }

// TestDiscoveryAcceptedFirstTime creates entities of kinds that have optional topics and checks
// Home Assistant's own error log: the first discovery config of each must be valid (ROADMAP 1 said
// the first publish was rejected with "MQTT topic name/filter must not be empty").
func TestDiscoveryAcceptedFirstTime(t *testing.T) {
	e := newMQTTTestEnv(t)
	dev := *e.device()
	ctx := e.ctx

	creators := map[string]func() (deleter, error){
		"date": func() (deleter, error) {
			return wrap(date.NewDevice(ctx, e.mqtt, e.prefix+"/da", date.WithName(e.prefix+" da"), date.WithDeviceDetails(dev)))
		},
		"datetime": func() (deleter, error) {
			return wrap(datetime.NewDevice(ctx, e.mqtt, e.prefix+"/dtm", datetime.WithName(e.prefix+" dtm"), datetime.WithDeviceDetails(dev)))
		},
		"time": func() (deleter, error) {
			return wrap(hatime.NewDevice(ctx, e.mqtt, e.prefix+"/tm", hatime.WithName(e.prefix+" tm"), hatime.WithDeviceDetails(dev)))
		},
		"infrared": func() (deleter, error) {
			// schema ("emitter" or "receiver") is required, and only the caller knows it.
			return wrap(infrared.NewDevice(ctx, e.mqtt, e.prefix+"/ir", infrared.WithName(e.prefix+" ir"), infrared.WithDeviceDetails(dev),
				infrared.WithConfig(func(c *infrared.Config) { c.Schema = "emitter" })))
		},
		"button": func() (deleter, error) {
			return wrap(button.NewDevice(ctx, e.mqtt, e.prefix+"/b", button.WithName(e.prefix+" b"), button.WithDeviceDetails(dev)))
		},
		"lock": func() (deleter, error) {
			return wrap(lock.NewDevice(ctx, e.mqtt, e.prefix+"/l", lock.WithName(e.prefix+" l"), lock.WithDeviceDetails(dev)))
		},
		"scene": func() (deleter, error) {
			return wrap(scene.NewDevice(ctx, e.mqtt, e.prefix+"/s", scene.WithName(e.prefix+" s"), scene.WithDeviceDetails(dev)))
		},
		"fan": func() (deleter, error) {
			return wrap(fan.NewDevice(ctx, e.mqtt, e.prefix+"/f", fan.WithName(e.prefix+" f"), fan.WithDeviceDetails(dev)))
		},
		"valve": func() (deleter, error) {
			return wrap(valve.NewDevice(ctx, e.mqtt, e.prefix+"/v", valve.WithName(e.prefix+" v"), valve.WithDeviceDetails(dev)))
		},
		"update": func() (deleter, error) {
			return wrap(update.NewDevice(ctx, e.mqtt, e.prefix+"/u", update.WithName(e.prefix+" u"), update.WithDeviceDetails(dev)))
		},
		"select": func() (deleter, error) {
			return wrap(selects.NewDevice(ctx, e.mqtt, e.prefix+"/sel", selects.WithName(e.prefix+" sel"), selects.WithDeviceDetails(dev),
				selects.WithOptions("one", "two")))
		},
		"lawn_mower": func() (deleter, error) {
			return wrap(lawnmower.NewDevice(ctx, e.mqtt, e.prefix+"/m", lawnmower.WithName(e.prefix+" m"), lawnmower.WithDeviceDetails(dev)))
		},
		"text": func() (deleter, error) {
			return wrap(text.NewDevice(ctx, e.mqtt, e.prefix+"/t", text.WithName(e.prefix+" t"), text.WithDeviceDetails(dev)))
		},
		"number": func() (deleter, error) {
			return wrap(number.NewDevice(ctx, e.mqtt, e.prefix+"/n", number.WithName(e.prefix+" n"), number.WithDeviceDetails(dev)))
		},
		"event": func() (deleter, error) {
			return wrap(event.NewDevice(ctx, e.mqtt, e.prefix+"/ev", event.WithName(e.prefix+" ev"), event.WithDeviceDetails(dev),
				event.WithConfig(func(c *event.Config) { c.EventTypes = []string{"press"} })))
		},
		"camera": func() (deleter, error) {
			return wrap(camera.NewDevice(ctx, e.mqtt, e.prefix+"/cam", camera.WithName(e.prefix+" cam"), camera.WithDeviceDetails(dev)))
		},
		"image": func() (deleter, error) {
			return wrap(image.NewDevice(ctx, e.mqtt, e.prefix+"/img", image.WithName(e.prefix+" img"), image.WithDeviceDetails(dev)))
		},
		"notify": func() (deleter, error) {
			return wrap(notify.NewDevice(ctx, e.mqtt, e.prefix+"/nt", notify.WithName(e.prefix+" nt"), notify.WithDeviceDetails(dev)))
		},
		"light": func() (deleter, error) {
			return wrap(light.NewDevice(ctx, e.mqtt, e.prefix+"/li", light.WithName(e.prefix+" li"), light.WithDeviceDetails(dev)))
		},
		"cover": func() (deleter, error) {
			return wrap(cover.NewDevice(ctx, e.mqtt, e.prefix+"/co", cover.WithName(e.prefix+" co"), cover.WithDeviceDetails(dev)))
		},
		"climate": func() (deleter, error) {
			return wrap(climate.NewDevice(ctx, e.mqtt, e.prefix+"/cl", climate.WithName(e.prefix+" cl"), climate.WithDeviceDetails(dev)))
		},
		"vacuum": func() (deleter, error) {
			return wrap(vacuum.NewDevice(ctx, e.mqtt, e.prefix+"/va", vacuum.WithName(e.prefix+" va"), vacuum.WithDeviceDetails(dev)))
		},
		"siren": func() (deleter, error) {
			return wrap(siren.NewDevice(ctx, e.mqtt, e.prefix+"/si", siren.WithName(e.prefix+" si"), siren.WithDeviceDetails(dev)))
		},
		"humidifier": func() (deleter, error) {
			return wrap(humidifier.NewDevice(ctx, e.mqtt, e.prefix+"/hu", humidifier.WithName(e.prefix+" hu"), humidifier.WithDeviceDetails(dev)))
		},
		"water_heater": func() (deleter, error) {
			return wrap(waterheater.NewDevice(ctx, e.mqtt, e.prefix+"/wh", waterheater.WithName(e.prefix+" wh"), waterheater.WithDeviceDetails(dev)))
		},
		"alarm_control_panel": func() (deleter, error) {
			return wrap(alarmcontrolpanel.NewDevice(ctx, e.mqtt, e.prefix+"/al", alarmcontrolpanel.WithName(e.prefix+" al"), alarmcontrolpanel.WithDeviceDetails(dev)))
		},
		"sensor": func() (deleter, error) {
			return wrap(sensor.NewDevice(ctx, e.mqtt, e.prefix+"/se", sensor.WithName(e.prefix+" se"), sensor.WithDeviceDetails(dev)))
		},
		"binary_sensor": func() (deleter, error) {
			return wrap(binarysensor.NewDevice(ctx, e.mqtt, e.prefix+"/bs", binarysensor.WithName(e.prefix+" bs"), binarysensor.WithDeviceDetails(dev)))
		},
		"switch": func() (deleter, error) {
			return wrap(switches.NewDevice(ctx, e.mqtt, e.prefix+"/sw", switches.WithName(e.prefix+" sw"), switches.WithDeviceDetails(dev)))
		},
		"device_tracker": func() (deleter, error) {
			return wrap(devicetracker.NewDevice(ctx, e.mqtt, e.prefix+"/dt", devicetracker.WithName(e.prefix+" dt"), devicetracker.WithDeviceDetails(dev)))
		},
	}
	for kind, create := range creators {
		device, err := create()
		require.NoError(t, err, kind)
		t.Cleanup(func() { device.Delete(context.Background()) })
	}

	// Give Home Assistant time to process every config, then read its log.
	time.Sleep(8 * time.Second)
	log, err := e.rest.GetErrorLog(context.Background())
	require.NoError(t, err)
	slug := strings.ReplaceAll(e.prefix, "-", "_")
	for _, line := range strings.Split(log, "\n") {
		if strings.Contains(line, e.prefix) || strings.Contains(line, slug) {
			t.Errorf("Home Assistant logged a problem for an entity of this run: %s", line)
		}
	}
	for kind := range creators {
		e.findEntity(t, kind)
	}
}
