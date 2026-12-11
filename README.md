# homeassistant-go

A Go client for Home Assistant over REST, WebSocket and MQTT discovery, with one typed package per
entity domain. The packages are generated from Home Assistant's own code, at the release pinned in
[UPSTREAM.md](UPSTREAM.md).

```
go get github.com/taumatix/homeassistant-go@v1.3.0
```

**Documentation: [homeassistant-go.taumatix.dev](https://homeassistant-go.taumatix.dev)**, with
guides and a [reference page for every entity domain](https://homeassistant-go.taumatix.dev/entities/).

Coming from an earlier copy of this library? The API changed completely: see
[MIGRATION.md](MIGRATION.md).

## What is where

| Package | What it is |
|---|---|
| `domains/<domain>` | one per entity domain (`climate`, `light`, `sensor`, …): types, MQTT discovery config, a controller and a served device |
| `api` | REST and WebSocket client |
| `mqtt` | MQTT client, discovery, and the core of served devices |
| `entity` | what the domains and transports share, including the `Transport` interface |
| `ha` (module root) | shared wire types |

`switch` and `select` are Go keywords, so those packages are `domains/switches` and
`domains/selects`. Not every domain has every part: a domain without MQTT support in Home Assistant
has no `Config` or `Device`.

## Control entities

The same calls work over HTTP and over MQTT: pass either client.

```go
import (
    "github.com/taumatix/homeassistant-go/api"
    "github.com/taumatix/homeassistant-go/domains/climate"
    "github.com/taumatix/homeassistant-go/domains/light"
)

c := api.NewClient(api.WithBaseURL("http://localhost:8123"), api.WithAuthToken(token))

kitchen := light.Get(c, "kitchen") // the "light." prefix is optional
err := kitchen.TurnOn(ctx, light.BrightnessPct(80), light.Transition(2))

hvac := climate.Get(c, "living_room")
state, err := hvac.State(ctx) // typed snapshot
err = hvac.SetHVACMode(ctx, climate.HVACModeHeat)
err = hvac.SetTemperature(ctx, 21.5)

// old is nil for an entity not seen before, new is nil when it is removed
unsubscribe, err := hvac.Subscribe(ctx, func(old, new *climate.State) {
    fmt.Println(new.State)
})
defer unsubscribe(ctx)

all, err := climate.List(ctx, c)
```

Over MQTT, entities are those announced through MQTT discovery, and commands go to the topics in
their discovery config:

```go
mc := mqtt.NewClient(mqtt.WithBroker("tcp://localhost:1883"))
err := mc.Connect(ctx, nil) // nil authenticator: anonymous
defer mc.Close(context.Background())

hvac := climate.Get(mc, "living_room") // discovery object path or unique_id
err = hvac.SetFanMode(ctx, climate.FanModeLow)
```

MQTT 5.0 is the default; `mqtt.WithProtocolVersion(mqtt.V311)` speaks 3.1.1. Both take a user name
and password (`mc.Connect(ctx, mqtt.Credentials{Username: u, Password: p})`), TLS with a private
certificate authority, and mutual TLS (`mqtt.WithTLSConfig`, built from files by
`mqtt.LoadTLSConfig`). MQTT 5.0 also takes enhanced authentication: SCRAM-SHA-256 and -512 through
`mqtt.WithEnhancedAuth(mqtt.SCRAMSHA256(user, password))`, or your own `mqtt.EnhancedAuthenticator`.
See [authentication and TLS](https://homeassistant-go.taumatix.dev/guides/operating/#authentication).

A command that does not exist over MQTT returns `ha.ErrNotSupportedOverMQTT`. A topic that has a
Jinja template is refused for commands and skipped for state, because only Home Assistant can
render it.

The client reads discovery in every form Home Assistant accepts: abbreviated keys, the `~` topic
base, and one payload describing a whole device. It subscribes to `<prefix>/<domain>/...` and
`<prefix>/device/...`, so a broker with access rules must allow both.
`mqtt.ExpandDiscoveryConfig` turns a short payload into the full form a domain `Config` reads.

## Serve your own devices

```go
device, err := climate.NewDevice(ctx, mc, "living-room-hvac",
    climate.WithName("Living Room HVAC"),
    climate.WithHVACModes(climate.HVACModeOff, climate.HVACModeHeat),
    climate.WithFanModes(climate.FanModeLow, climate.FanModeHigh),
    climate.WithTemperatureLimits(5, 30),
)

device.OnHVACModeCommand(func(ctx context.Context, mode climate.HVACMode) error { // HA -> device
    return device.ReportHVACMode(ctx, mode) // device -> HA, retained
})
device.OnTemperatureCommand(func(ctx context.Context, target float64) error {
    return device.ReportTargetTemperature(ctx, target)
})
err = device.ReportCurrentTemperature(ctx, 21.5)

defer device.Close(ctx) // report offline; device.Delete removes the entity
```

`WithConfig` sets any discovery option the other options do not cover. For a platform or option the
domain packages do not cover at all, `mqtt.Client.Announce` serves a device from your own config and
command routes.

### Topics

```
Discovery: <discovery prefix>/<component>/[<node_id>/]<object_id>/config
State:     <topic root>/<component>/<object_id>/.../state
Command:   <topic root>/<component>/<object_id>/.../set
```

`WithDiscoveryPrefix` (default `homeassistant`) moves the discovery topics, and `WithTopicRoot`
(default `homeassistant-go`) moves the others. A broker with access rules needs both. A device keeps
the topics it was announced with.

## REST and WebSocket

```go
states, err := c.GetStates(ctx)
changed, err := c.CallService(ctx, "light", "turn_on", map[string]any{"entity_id": "light.kitchen"})

conn, err := c.ConnectWebSocket(ctx)
defer conn.Close()
subscription, err := conn.SubscribeEvents(ctx, "state_changed", func(event api.WSEvent) {
    if changed, err := event.StateChanged(); err == nil {
        fmt.Println(changed.EntityID)
    }
})
defer conn.UnsubscribeEvents(ctx, subscription)
```

## Testing your own code

- **Unit tests:** implement `entity.Transport` and `entity.Link`, and pass your fake to any domain
  package. These interfaces do not gain methods within a major version.
- **Wire tests:** `mqtt/mqtttest` starts an in-process MQTT broker, and `api/apitest` is an HTTP
  fake of the REST API. Both are driven by a real client.

## Development

```bash
make test            # unit tests, no containers
make integration     # a real Home Assistant and Mosquitto
make generate        # go generate ./...: domains/, icons/ and the docs/ site (offline)
make generate-check  # fail if the committed output differs
make fetch-spec      # re-read the spec from Home Assistant's container image
make spec-drift      # fail if that image declares something else than the committed spec
make extract-test    # the extractor's own tests
make docs-serve      # generate, then serve the documentation site on :8000
make docs-links      # fetch every page the site links to (network)
```

[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) explains the design and the generator. The one rule:
generate declarations, write behaviour by hand.

`make integration` uses Docker Compose. With Apple `container` instead, run
`eval "$(internal/test/testdata/container.sh up)"`, then `make integration`, then
`internal/test/testdata/container.sh down`.

`cmd/demo` serves a demo device and `cmd/mqtt-test` checks MQTT connectivity. The root
`docker-compose.yaml` starts Home Assistant on :8123 and Mosquitto on :1883 for them.

## License

Apache-2.0, see [LICENSE](LICENSE). What this library is built against is in
[UPSTREAM.md](UPSTREAM.md), and what is planned is in [ROADMAP.md](ROADMAP.md).
