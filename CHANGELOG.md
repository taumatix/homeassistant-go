# Changelog

What changed for someone depending on this library. The format is
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[semantic versioning](https://semver.org/spec/v2.0.0.html); the public Go API is additive within a
major version.

## [Unreleased]

## [1.0.0] - 2026-11-30

The first release. It replaces the private tags `v0.1.0` to `v1.1.0`, which were removed: if you
used one, read [MIGRATION.md](MIGRATION.md).

- REST and WebSocket client, and an MQTT client with MQTT discovery.
- One typed package per Home Assistant entity domain under `domains/`: control entities over HTTP
  or MQTT through the same calls, and serve your own MQTT devices.
- `entity.Transport`, which you can implement to fake Home Assistant in tests; `mqtt/mqtttest` and
  `api/apitest` for wire-level tests.
- Reads MQTT discovery in every form Home Assistant accepts: abbreviated keys, the `~` topic base
  and device-based discovery.
- Generated from Home Assistant core 2026.11.3, and tested against a real one.
