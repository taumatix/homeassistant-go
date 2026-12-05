// Package examples holds the code the documentation guides show. The guides
// quote the regions between "docs:begin <name>" and "docs:end"; the tests here
// run them against a real MQTT broker and an HTTP fake of Home Assistant, so a
// guide cannot show code that does not work.
package examples

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/api"
	"github.com/taumatix/homeassistant-go/domains/climate"
	"github.com/taumatix/homeassistant-go/domains/light"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/entity"
	"github.com/taumatix/homeassistant-go/mqtt"
)

// FirstCommand turns a light on over HTTP.
func FirstCommand(ctx context.Context, baseURL, token string) error {
	// docs:begin first-command
	client := api.NewClient(api.WithBaseURL(baseURL), api.WithAuthToken(token))
	defer func() { _ = client.Close() }() // closes the WebSocket, if one was opened

	kitchen := light.Get(client, "kitchen") // the "light." prefix is optional
	err := kitchen.TurnOn(ctx, light.BrightnessPct(80), light.Transition(2))
	// docs:end
	return err
}

// ReadState reads a typed snapshot of a thermostat.
func ReadState(ctx context.Context, transport entity.Transport) (string, error) {
	// docs:begin read-state
	thermostat := climate.Get(transport, "living_room")

	state, err := thermostat.State(ctx)
	if err != nil {
		return "", err
	}
	mode := climate.HVACModeOf(state) // "unavailable" and "unknown" are HVACModeUnknown

	summary := string(mode)
	// Attributes Home Assistant may leave out are pointers.
	if current := state.Attributes.CurrentTemperature; current != nil {
		summary = fmt.Sprintf("%s at %.1f", mode, *current)
	}
	// docs:end
	return summary, nil
}

// Command sends two thermostat commands.
func Command(ctx context.Context, transport entity.Transport) error {
	// docs:begin command
	thermostat := climate.Get(transport, "living_room")

	if err := thermostat.SetHVACMode(ctx, climate.HVACModeHeat); err != nil {
		return err
	}
	if err := thermostat.SetTemperature(ctx, 21.5); err != nil {
		return err
	}
	// docs:end
	return nil
}

// Watch follows a thermostat until the returned function is called.
func Watch(ctx context.Context, transport entity.Transport, changed func(string)) (ha.Unsubscribe, error) {
	// docs:begin watch
	thermostat := climate.Get(transport, "living_room")

	// old is nil for an entity not seen before, new is nil when it is removed.
	unsubscribe, err := thermostat.Subscribe(ctx, func(old, new *climate.State) {
		if new != nil {
			changed(new.State)
		}
	})
	// docs:end
	return unsubscribe, err
}

// List returns the ids of every thermostat the transport can see.
func List(ctx context.Context, transport entity.Transport) ([]string, error) {
	ids := []string{}
	// docs:begin list
	thermostats, err := climate.List(ctx, transport)
	if err != nil {
		return nil, err
	}
	for _, thermostat := range thermostats {
		ids = append(ids, thermostat.ID())
	}
	// docs:end
	return ids, nil
}

// OverMQTT connects the transport which reaches discovered entities.
func OverMQTT(ctx context.Context, broker string) (*mqtt.Client, error) {
	// docs:begin over-mqtt
	client := mqtt.NewClient(mqtt.WithBroker(broker))
	if err := client.Connect(ctx, nil); err != nil { // nil authenticator: anonymous
		return nil, err
	}
	// The same domain packages now work over MQTT:
	// climate.Get(client, "living_room") takes a discovery object path or a unique_id.
	// docs:end
	return client, nil
}

// Toggle shows a command which only exists over HTTP.
func Toggle(ctx context.Context, transport entity.Transport) (bool, error) {
	// docs:begin not-over-mqtt
	err := light.Get(transport, "kitchen").Toggle(ctx)
	if errors.Is(err, ha.ErrNotSupportedOverMQTT) {
		// climate, light and others have services MQTT has no topic for.
		return false, nil
	}
	// docs:end
	return err == nil, err
}

// Thermostat serves a climate entity.
func Thermostat(ctx context.Context, client *mqtt.Client) (*climate.Device, error) {
	// docs:begin serve-device
	device, err := climate.NewDevice(ctx, client, "living-room-hvac",
		climate.WithName("Living Room HVAC"),
		climate.WithHVACModes(climate.HVACModeOff, climate.HVACModeHeat),
		climate.WithFanModes(climate.FanModeLow, climate.FanModeHigh),
		climate.WithTemperatureLimits(5, 30),
	)
	if err != nil {
		return nil, err
	}

	// Home Assistant to the device: apply the command, then report what is now true.
	device.OnHVACModeCommand(func(ctx context.Context, mode climate.HVACMode) error {
		return device.ReportHVACMode(ctx, mode)
	})
	device.OnTemperatureCommand(func(ctx context.Context, target float64) error {
		return device.ReportTargetTemperature(ctx, target)
	})

	// The device to Home Assistant. State is retained by default.
	if err := device.ReportCurrentTemperature(ctx, 21.5); err != nil {
		return nil, err
	}
	// docs:end
	return device, nil
}

// Grouped serves two sensors of one physical device.
func Grouped(ctx context.Context, client *mqtt.Client) ([]*sensor.Device, error) {
	// docs:begin device-details
	// Home Assistant groups the entities that share a device identifier.
	station := ha.MQTTDeviceDetails{
		Identifiers:  []string{"weather-station-1"},
		Name:         "Weather station",
		Manufacturer: "Example",
	}

	temperature, err := sensor.NewDevice(ctx, client, "station_temperature",
		sensor.WithName("Temperature"),
		sensor.WithDeviceDetails(station),
		// WithConfig sets any discovery option the other options do not cover.
		sensor.WithConfig(func(config *sensor.Config) {
			config.UnitOfMeasurement = ha.P("°C")
			config.ExpireAfter = ha.P(120)
		}),
	)
	if err != nil {
		return nil, err
	}
	// With expire_after, do not retain: the broker would replay an expired value.
	if err := temperature.ReportState(ctx, "21.5", mqtt.StateRetained(false)); err != nil {
		return nil, err
	}
	// docs:end
	humidity, err := sensor.NewDevice(ctx, client, "station_humidity",
		sensor.WithName("Humidity"), sensor.WithDeviceDetails(station))
	if err != nil {
		return nil, err
	}
	return []*sensor.Device{temperature, humidity}, nil
}

// Resilient configures a client for a long-running service.
func Resilient(ctx context.Context, broker string, logger *slog.Logger, republish func()) (*mqtt.Client, error) {
	// docs:begin resilient-client
	client := mqtt.NewClient(
		mqtt.WithBroker(broker),
		mqtt.WithClientID("my-service"),
		// Without these, connection and subscription failures are not visible.
		mqtt.WithLogger(logger),
		mqtt.WithOnError(func(err error) { logger.Error("mqtt", "error", err) }),
		// Runs on the first connection and after every reconnect: republish state
		// here, in case the broker forgot its retained messages.
		mqtt.WithOnConnectionUp(republish),
		// The broker publishes this if the process dies without disconnecting.
		mqtt.WithWill(mqtt.Will{Topic: "my-service/availability", Payload: []byte("offline"), QoS: 1, Retain: true}),
	)
	err := client.Connect(ctx, nil)
	// docs:end
	return client, err
}

// Secured connects with a client certificate and a password, files given as
// Home Assistant's MQTT integration asks for them.
func Secured(ctx context.Context, broker, caFile, certFile, keyFile, username, password string) (*mqtt.Client, error) {
	// docs:begin secured-client
	// caFile is the authority that signed the broker's certificate ("" trusts
	// the system's); certFile and keyFile are for mutual TLS ("" for neither).
	tlsConfig, err := mqtt.LoadTLSConfig(caFile, certFile, keyFile)
	if err != nil {
		return nil, err
	}
	client := mqtt.NewClient(
		mqtt.WithBroker(broker), // mqtts://broker:8883
		mqtt.WithClientID("my-device"),
		mqtt.WithTLSConfig(tlsConfig),
	)
	// Pass nil instead for a broker that authenticates by certificate alone.
	err = client.Connect(ctx, mqtt.Credentials{Username: username, Password: password})
	// docs:end
	return client, err
}

// Expand reads a short discovery payload into a typed config.
func Expand(payload []byte) (light.Config, error) {
	var config light.Config
	// docs:begin expand
	// Integrations announce abbreviated keys and a "~" topic base.
	// Config types read the full form only, so expand first.
	full, err := mqtt.ExpandDiscoveryConfig(payload)
	if err != nil {
		return config, err
	}
	err = json.Unmarshal(full, &config)
	// docs:end
	return config, err
}

// REST reads states and calls a service by name.
func REST(ctx context.Context, client *api.Client) (int, error) {
	// docs:begin rest
	states, err := client.GetStates(ctx)
	if err != nil {
		return 0, err
	}
	// Any service, typed or not. It returns the states which changed.
	_, err = client.CallService(ctx, "light", "turn_on", map[string]any{"entity_id": "light.kitchen"})
	var status *api.StatusError
	if errors.As(err, &status) && status.Code == http.StatusBadRequest {
		return 0, fmt.Errorf("the call was refused: %s", status.Body)
	}
	// docs:end
	return len(states), err
}

// Events subscribes to state changes over WebSocket.
func Events(ctx context.Context, client *api.Client, changed func(entityID string)) (func() error, error) {
	// docs:begin websocket
	conn, err := client.ConnectWebSocket(ctx)
	if err != nil {
		return nil, err
	}
	subscription, err := conn.SubscribeEvents(ctx, "state_changed", func(event api.WSEvent) {
		if data, err := event.StateChanged(); err == nil {
			changed(data.EntityID)
		}
	})
	if err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	// Later: conn.UnsubscribeEvents(ctx, subscription), then conn.Close().
	// conn.Done() is closed when the connection ends; reconnect from there.
	// docs:end
	stop := func() error {
		return errors.Join(conn.UnsubscribeEvents(ctx, subscription), conn.Close())
	}
	return stop, nil
}
