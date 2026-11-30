package wirecontract_test

import (
	"context"

	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/mqtt"

	"github.com/taumatix/homeassistant-go/domains/airquality"
	"github.com/taumatix/homeassistant-go/domains/aitask"
	"github.com/taumatix/homeassistant-go/domains/alarmcontrolpanel"
	"github.com/taumatix/homeassistant-go/domains/assistsatellite"
	"github.com/taumatix/homeassistant-go/domains/binarysensor"
	"github.com/taumatix/homeassistant-go/domains/button"
	"github.com/taumatix/homeassistant-go/domains/calendar"
	"github.com/taumatix/homeassistant-go/domains/camera"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/domains/conversation"
	"github.com/taumatix/homeassistant-go/domains/cover"
	"github.com/taumatix/homeassistant-go/domains/date"
	"github.com/taumatix/homeassistant-go/domains/datetime"
	"github.com/taumatix/homeassistant-go/domains/devicetracker"
	"github.com/taumatix/homeassistant-go/domains/event"
	"github.com/taumatix/homeassistant-go/domains/fan"
	"github.com/taumatix/homeassistant-go/domains/geolocation"
	"github.com/taumatix/homeassistant-go/domains/humidifier"
	"github.com/taumatix/homeassistant-go/domains/image"
	"github.com/taumatix/homeassistant-go/domains/imageprocessing"
	"github.com/taumatix/homeassistant-go/domains/infrared"
	"github.com/taumatix/homeassistant-go/domains/lawnmower"
	"github.com/taumatix/homeassistant-go/domains/light"
	"github.com/taumatix/homeassistant-go/domains/lock"
	"github.com/taumatix/homeassistant-go/domains/mediaplayer"
	"github.com/taumatix/homeassistant-go/domains/notify"
	"github.com/taumatix/homeassistant-go/domains/number"
	"github.com/taumatix/homeassistant-go/domains/radiofrequency"
	"github.com/taumatix/homeassistant-go/domains/remote"
	"github.com/taumatix/homeassistant-go/domains/scene"
	"github.com/taumatix/homeassistant-go/domains/selects"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/domains/siren"
	"github.com/taumatix/homeassistant-go/domains/stt"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/domains/text"
	"github.com/taumatix/homeassistant-go/domains/time"
	"github.com/taumatix/homeassistant-go/domains/todo"
	"github.com/taumatix/homeassistant-go/domains/tts"
	updates "github.com/taumatix/homeassistant-go/domains/update"
	"github.com/taumatix/homeassistant-go/domains/vacuum"
	"github.com/taumatix/homeassistant-go/domains/valve"
	"github.com/taumatix/homeassistant-go/domains/wakeword"
	"github.com/taumatix/homeassistant-go/domains/waterheater"
	"github.com/taumatix/homeassistant-go/domains/weather"
)

// adapter is the only part of the harness that names the public API. A domain
// without an MQTT integration has only httpHandle.
type adapter struct {
	kind            string
	newDevice       func(ctx context.Context, c *mqtt.Client, id string) (any, error)
	newDeviceAllSet func(ctx context.Context, c *mqtt.Client, id string) (any, error)
	newConfig       func() any
	mqttHandle      func(c *mqtt.Client, id string) any
	httpHandle      func(c *api.Client, id string) any
}

var adapters = []adapter{
	{
		kind:       "ai_task",
		httpHandle: func(c *api.Client, id string) any { return aitask.Get(c, id) },
	},
	{
		kind:       "air_quality",
		httpHandle: func(c *api.Client, id string) any { return airquality.Get(c, id) },
	},
	{
		kind: "alarm_control_panel",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return alarmcontrolpanel.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return alarmcontrolpanel.NewDevice(ctx, c, id, alarmcontrolpanel.WithConfig(func(config *alarmcontrolpanel.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &alarmcontrolpanel.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return alarmcontrolpanel.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return alarmcontrolpanel.Get(c, id) },
	},
	{
		kind:       "assist_satellite",
		httpHandle: func(c *api.Client, id string) any { return assistsatellite.Get(c, id) },
	},
	{
		kind: "binary_sensor",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return binarysensor.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return binarysensor.NewDevice(ctx, c, id, binarysensor.WithConfig(func(config *binarysensor.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &binarysensor.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return binarysensor.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return binarysensor.Get(c, id) },
	},
	{
		kind: "button",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return button.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return button.NewDevice(ctx, c, id, button.WithConfig(func(config *button.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &button.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return button.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return button.Get(c, id) },
	},
	{
		kind:       "calendar",
		httpHandle: func(c *api.Client, id string) any { return calendar.Get(c, id) },
	},
	{
		kind: "camera",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return camera.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return camera.NewDevice(ctx, c, id, camera.WithConfig(func(config *camera.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &camera.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return camera.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return camera.Get(c, id) },
	},
	{
		kind: "climate",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return climate.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return climate.NewDevice(ctx, c, id, climate.WithConfig(func(config *climate.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &climate.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return climate.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return climate.Get(c, id) },
	},
	{
		kind:       "conversation",
		httpHandle: func(c *api.Client, id string) any { return conversation.Get(c, id) },
	},
	{
		kind: "cover",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return cover.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return cover.NewDevice(ctx, c, id, cover.WithConfig(func(config *cover.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &cover.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return cover.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return cover.Get(c, id) },
	},
	{
		kind: "date",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return date.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return date.NewDevice(ctx, c, id, date.WithConfig(func(config *date.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &date.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return date.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return date.Get(c, id) },
	},
	{
		kind: "datetime",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return datetime.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return datetime.NewDevice(ctx, c, id, datetime.WithConfig(func(config *datetime.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &datetime.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return datetime.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return datetime.Get(c, id) },
	},
	{
		kind: "device_tracker",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return devicetracker.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return devicetracker.NewDevice(ctx, c, id, devicetracker.WithConfig(func(config *devicetracker.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &devicetracker.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return devicetracker.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return devicetracker.Get(c, id) },
	},
	{
		kind: "event",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return event.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return event.NewDevice(ctx, c, id, event.WithConfig(func(config *event.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &event.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return event.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return event.Get(c, id) },
	},
	{
		kind: "fan",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return fan.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return fan.NewDevice(ctx, c, id, fan.WithConfig(func(config *fan.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &fan.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return fan.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return fan.Get(c, id) },
	},
	{
		kind:       "geo_location",
		httpHandle: func(c *api.Client, id string) any { return geolocation.Get(c, id) },
	},
	{
		kind: "humidifier",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return humidifier.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return humidifier.NewDevice(ctx, c, id, humidifier.WithConfig(func(config *humidifier.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &humidifier.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return humidifier.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return humidifier.Get(c, id) },
	},
	{
		kind: "image",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return image.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return image.NewDevice(ctx, c, id, image.WithConfig(func(config *image.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &image.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return image.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return image.Get(c, id) },
	},
	{
		kind:       "image_processing",
		httpHandle: func(c *api.Client, id string) any { return imageprocessing.Get(c, id) },
	},
	{
		kind: "infrared",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return infrared.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return infrared.NewDevice(ctx, c, id, infrared.WithConfig(func(config *infrared.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &infrared.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return infrared.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return infrared.Get(c, id) },
	},
	{
		kind: "lawn_mower",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return lawnmower.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return lawnmower.NewDevice(ctx, c, id, lawnmower.WithConfig(func(config *lawnmower.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &lawnmower.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return lawnmower.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return lawnmower.Get(c, id) },
	},
	{
		kind: "light",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return light.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return light.NewDevice(ctx, c, id, light.WithConfig(func(config *light.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &light.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return light.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return light.Get(c, id) },
	},
	{
		kind: "lock",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return lock.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return lock.NewDevice(ctx, c, id, lock.WithConfig(func(config *lock.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &lock.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return lock.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return lock.Get(c, id) },
	},
	{
		kind:       "media_player",
		httpHandle: func(c *api.Client, id string) any { return mediaplayer.Get(c, id) },
	},
	{
		kind: "notify",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return notify.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return notify.NewDevice(ctx, c, id, notify.WithConfig(func(config *notify.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &notify.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return notify.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return notify.Get(c, id) },
	},
	{
		kind: "number",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return number.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return number.NewDevice(ctx, c, id, number.WithConfig(func(config *number.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &number.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return number.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return number.Get(c, id) },
	},
	{
		kind:       "radio_frequency",
		httpHandle: func(c *api.Client, id string) any { return radiofrequency.Get(c, id) },
	},
	{
		kind:       "remote",
		httpHandle: func(c *api.Client, id string) any { return remote.Get(c, id) },
	},
	{
		kind: "scene",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return scene.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return scene.NewDevice(ctx, c, id, scene.WithConfig(func(config *scene.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &scene.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return scene.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return scene.Get(c, id) },
	},
	{
		kind: "select",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return selects.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return selects.NewDevice(ctx, c, id, selects.WithConfig(func(config *selects.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &selects.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return selects.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return selects.Get(c, id) },
	},
	{
		kind: "sensor",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return sensor.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return sensor.NewDevice(ctx, c, id, sensor.WithConfig(func(config *sensor.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &sensor.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return sensor.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return sensor.Get(c, id) },
	},
	{
		kind: "siren",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return siren.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return siren.NewDevice(ctx, c, id, siren.WithConfig(func(config *siren.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &siren.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return siren.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return siren.Get(c, id) },
	},
	{
		kind:       "stt",
		httpHandle: func(c *api.Client, id string) any { return stt.Get(c, id) },
	},
	{
		kind: "switch",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return switches.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return switches.NewDevice(ctx, c, id, switches.WithConfig(func(config *switches.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &switches.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return switches.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return switches.Get(c, id) },
	},
	{
		kind: "text",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return text.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return text.NewDevice(ctx, c, id, text.WithConfig(func(config *text.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &text.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return text.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return text.Get(c, id) },
	},
	{
		kind: "time",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return time.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return time.NewDevice(ctx, c, id, time.WithConfig(func(config *time.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &time.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return time.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return time.Get(c, id) },
	},
	{
		kind:       "todo",
		httpHandle: func(c *api.Client, id string) any { return todo.Get(c, id) },
	},
	{
		kind:       "tts",
		httpHandle: func(c *api.Client, id string) any { return tts.Get(c, id) },
	},
	{
		kind: "update",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return updates.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return updates.NewDevice(ctx, c, id, updates.WithConfig(func(config *updates.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &updates.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return updates.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return updates.Get(c, id) },
	},
	{
		kind: "vacuum",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return vacuum.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return vacuum.NewDevice(ctx, c, id, vacuum.WithConfig(func(config *vacuum.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &vacuum.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return vacuum.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return vacuum.Get(c, id) },
	},
	{
		kind: "valve",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return valve.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return valve.NewDevice(ctx, c, id, valve.WithConfig(func(config *valve.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &valve.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return valve.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return valve.Get(c, id) },
	},
	{
		kind:       "wake_word",
		httpHandle: func(c *api.Client, id string) any { return wakeword.Get(c, id) },
	},
	{
		kind: "water_heater",
		newDevice: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return waterheater.NewDevice(ctx, c, id)
		},
		newDeviceAllSet: func(ctx context.Context, c *mqtt.Client, id string) (any, error) {
			return waterheater.NewDevice(ctx, c, id, waterheater.WithConfig(func(config *waterheater.Config) { fill(config, "", false) }))
		},
		newConfig:  func() any { return &waterheater.Config{} },
		mqttHandle: func(c *mqtt.Client, id string) any { return waterheater.Get(c, id) },
		httpHandle: func(c *api.Client, id string) any { return waterheater.Get(c, id) },
	},
	{
		kind:       "weather",
		httpHandle: func(c *api.Client, id string) any { return weather.Get(c, id) },
	},
}
