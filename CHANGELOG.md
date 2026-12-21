# Changelog

What changed for someone depending on this library. The format is
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[semantic versioning](https://semver.org/spec/v2.0.0.html); the public Go API is additive within a
major version.

## [Unreleased]

## [1.4.0] - 2026-12-21

- Fixed: when a restored entity subscription's new connection dropped before the client had recorded
  the subscription on it, `WithOnError` was not told about the gap in changes and the subscription was
  restored without a word. It is reported now, once per drop, and the same holds for the first connection when
  its first change drops it before `Subscribe` has returned.
- Changed: `github.com/xdg-go/scram` v1.4.0 to v1.4.1, which only raises its `stringprep` dependency to v1.0.5. The SCRAM tests pass; the EMQX end-to-end test was not run here.
- Added: a WebSocket connection pings Home Assistant every 30 seconds and closes itself if there is
  no answer within 10. A connection the network had dropped without closing (a NAT timeout) used to
  stay open and silent for ever, so `Done` never fired and entity subscriptions were never restored.
  `api.WithWebSocketKeepAlive(interval, timeout)` changes the times; an interval of zero turns the
  ping off.
- Fixed: two `mqtt.Client.Subscribe` or `Unsubscribe` calls at once could take a subscription away
  again: the list each applied was copied before it waited its turn, so an older copy applied last
  undid a newer one. The copy is now made when its turn comes. Found by reading the code; it did
  not show in stress runs.
- Fixed: over MQTT, a siren with only `command_off_template` was sent the raw off payload. `TurnOff`
  now returns the same error as for other command templates.
- Fixed: an entity subscription over the HTTP client (`Subscribe`) went silent for good when the
  WebSocket connection dropped, as on a Home Assistant restart. It is now made again, and
  `api.WithOnError` is told that changes in between are not delivered.
- Added: `mqtt.Client.SubscribeUnbounded`, which drops nothing. `Subscribe` keeps 256 waiting
  messages and drops the oldest, and a broker sends a retained message only once.
- Added: `mqtt.WithOnDrop`, told what `Subscribe` drops. Before, the only sign was a log line.

## [1.3.0] - 2026-12-11

- Generated from Home Assistant 2026.12.2, up from 2026.11.3, and tested against it.
- Added: the cover options `closed_tilt_positions`, `open_tilt_position`, `tilt_start_angle` and
  `tilt_end_angle`, with the matching attributes; the `single_press` and `multi_press` button
  events; `tts.TextToSpeechCommonOption`; `update.ReleaseNotesMessage`.
- Added: `domains/timerlist` for the new `timer_list` domain. Its three services that take a
  duration have no method yet; use `CallService`.
- `mediaplayer.StateValueStandby` stays although Home Assistant 2026.12 removed the state, so
  programs that name it still compile and older servers still decode.

## [1.2.0] - 2026-12-05

Every MQTT authentication, on MQTT 5.0 and 3.1.1: user name and password, TLS with a private
certificate authority, mutual TLS, and on MQTT 5.0 enhanced authentication with SCRAM. All of it
is covered by the v1 compatibility promise, and tested end to end against Mosquitto, EMQX and a
real Home Assistant. There is no v1.1.0: a private tag of that name existed before v1.0.0 (see
[MIGRATION.md](MIGRATION.md)), and reusing it would fail checksum verification wherever it was
downloaded.

- Fixed: over MQTT 3.1.1, an authenticator that returned an error made the client connect with no
  credentials, which a broker admitting anonymous clients accepted. The attempt now fails, as on
  MQTT 5.0, and `Connect` reports the authenticator's error.
- A broker that fails enhanced authentication's proof on a reconnect is now reported to
  `WithOnError` and `Client.Err()`, not only logged.
- `mqtttest.Broker.ReceivedConnect` tells whether a client's CONNECT reached the broker.

- MQTT 5.0 enhanced authentication: `mqtt.WithEnhancedAuth` runs an `mqtt.EnhancedAuthenticator`
  over the CONNECT, AUTH and CONNACK packets, and `mqtt.SCRAMSHA256` and `mqtt.SCRAMSHA512`
  implement SCRAM. The client checks the broker's final SCRAM message, and a broker that fails it
  is disconnected and `Connect` fails. Tested against EMQX 5.8.9.

- MQTT over TLS with a private certificate authority, and mutual TLS with a client certificate, on
  MQTT 5.0 and 3.1.1: `mqtt.WithTLSConfig`, and `mqtt.LoadTLSConfig` to build one from the CA,
  certificate and key files Home Assistant's MQTT integration asks for. `Connect` refuses a TLS
  configuration with a clear-text broker URL.
- `mqtt.Credentials` for a fixed user name and password, without writing an authenticator.
- A refused `Connect` now says why: the error carries the last attempt's failure (a bad password,
  `tls: certificate required`, a broker certificate that does not verify) after the context's own
  error, which `errors.Is` still finds. It used to be the bare deadline, with the reason only in
  the log.
- Fixed: MQTT 5.0 credentials without an `ExpiresAt`, or already expired, sent an undefined
  session expiry interval (on amd64 about 68 years, so the broker kept the session). They now keep
  the interval an anonymous client sends.
- Fixed: `api.WithEntityID` sent `entity_id`, which Home Assistant's logbook ignores, so
  `GetLogbookEntries` returned every entity's entries. It now sends `entity`.
- `mqtttest`: `NewTLS` starts a TLS broker, `RequireCredentials` checks a user name and password,
  and `Username` and `PeerCertificate` report what a client presented.

- Documentation at <https://homeassistant-go.taumatix.dev>: guides, and a page per entity domain
  with its commands on each transport, every exported name, and links to Home Assistant's own
  documentation.
- Doc comments say what the library does with each MQTT discovery option (who publishes to it, who
  reads it, what a template or default does) and where each attribute comes from over MQTT.
- Fixed documentation links to Home Assistant pages that do not exist, and doc comments on
  `api.Client` and `mqtt.Client` that named types from before v1.0.0.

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
