# Migrating to v1.0.0

The library was never public before v1.0.0. Earlier private tags (`v0.1.0` to `v1.1.0`) were
removed and the history rewritten, so this v1.0.0 replaces them under the same module path. A
machine that downloaded an old `v1.0.0` has its checksum cached: run `go clean -modcache`, and
delete the module's lines from `go.sum`.

Code that only uses the raw MQTT client (`mqtt.NewClient`, its options, `Connect`, `Subscribe`,
`Publish`, `Message`, `Will`) compiles unchanged. The typed entity API changed completely. The
compiler finds every old name.

## One package per domain

| Before | After |
|---|---|
| `ha.ClimateFanModeFanLow` | `climate.FanModeLow` |
| `ha.ClimateState` | `climate.State` |
| `ha.ClimateEntity` (attributes) | `climate.Attributes` |
| `ha.ClimateMQTTConfiguration` | `climate.Config` |
| `ha.ClimateFeatureFanMode` | `climate.FeatureFanMode` |
| `ha.LightBrightnessPct(80)` | `light.BrightnessPct(80)` |
| `ha.LightServiceOption`, … | `entity.ServiceOption` |
| `client.GetClimate("x")` | `climate.Get(client, "x")` |
| `client.ListClimates(ctx)` | `climate.List(ctx, client)` |
| `mqttClient.NewClimate(ctx, "x", opts...)` | `climate.NewDevice(ctx, mqttClient, "x", opts...)` |
| `*mqtt.ClimateDevice` | `*climate.Device` |
| `mqtt.WithClimateFanModes(...)` | `climate.WithFanModes(...)` |
| `ha.DeviceClassClimate` | `climate.Domain` |
| `entity.EntityID()` | `entity.ID()` |

`switch` and `select` are in `domains/switches` and `domains/selects`. Method names on entities and
devices (`SetFanMode`, `TurnOn`, `OnHVACModeCommand`, `ReportTargetTemperature`) are the same.

## Interfaces and fakes

The per-domain interfaces (`ha.Climate`, `ha.ClimateController`, …) and `ha.Sealed` are gone.
`climate.Get` returns a `*climate.Entity`; declare your own interface where you want one. To fake
Home Assistant, implement `entity.Transport` and `entity.Link`.

## Names and types now come from Home Assistant's code

The library used to follow the documentation. It now follows Home Assistant core, so:

- **Attributes use the names Home Assistant publishes.** For example `current_cover_position` is
  `current_position`, and `NativeMaxValue` is `MaxValue`. Attributes Home Assistant never
  publishes (`IsOn`, `NativeValue`, climate `precision`, …) are gone. The entity state is
  `State.State`.
- **Some constants had wrong values and are fixed:** climate fan and swing modes (`fan_on` is now
  `on`), humidifier modes (`mode_auto` is now `auto`), water heater modes (`state_eco` is now
  `eco`), and the CO and CO2 device classes (`carbon_monoxide`, `carbon_dioxide`). Redo any value
  you stored.
- **Discovery configs:** `Platform` is gone, `Availability` is a plain slice, options match core's
  schemas (so some changed type or optionality), and `update` no longer has `installed_version` or
  `latest_version` options. `lawnmower.Config.StartMowingTemplate` is gone.
- **Renamed types:** `ClimatePresets` is `climate.PresetMode`, `WeatherCondition` is
  `weather.StateValue`, `VacuumStateValue` is `vacuum.Activity`. Climate preset mode, fan
  direction and water heater operation mode take named string types; custom values still work.
- **Removed methods:** scene `Apply`, `Create` and `Reload` (they target no entity), valve
  `SetValvePosition` (it sent no position; use `SetPosition`), and the light `ColorTemp` option.
- **Generated helpers removed:** `IsEntity`, `NewEntity` and `NewMQTTConfiguration`. The
  `default:` struct tags are now doc comments.

## Behaviour

- **Allow `<discovery prefix>/device/#` on your broker.** The client also subscribes to
  device-based discovery (`<prefix>/device/+/config` and `<prefix>/device/+/+/config`). A broker
  access rule that refuses them makes discovery fail.
- Abbreviated keys, the `~` topic base and device-based discovery are now read.
- A config whose option has an unexpected type no longer hides the entity. Options are coerced
  as Home Assistant does: `"payload_on": 1` sends `1`, `"min_temp": "7"` reads as 7. One that
  cannot be coerced is left out of the state and logged; a configured payload which is not a
  string makes the command fail.
- A state change which does not decode is not delivered to `Subscribe`, and is reported to
  `mqtt.WithOnError` and `WithLogger`, or `api.WithOnError`.
- Topic ids Home Assistant would ignore are ignored.
- Discovery payloads have size limits Home Assistant does not: 1 MiB per payload, 1000
  components per device, 8 MiB in full form (`mqtt.MaxDiscovery…`). One past them is
  `mqtt.ErrDiscoveryTooLarge`: it is not discovered, and the client logs it (`WithLogger`).
- A failed discovery subscription is retried on the next use.
