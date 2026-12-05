# Roadmap

Ordered by how much each entry limits a real deployment: defects that act wrongly or silently
first, then things a deployment cannot do, then ergonomics.

## 1. Commands and state that can act wrongly

- **`Subscribe` cannot be lossless:** each subscription queues 256 messages and drops the oldest
  when full. A broker sends a retained message once, so a burst of them on a wildcard loses state
  until it next changes. The only sign is a `Warn` log, discarded without `WithLogger`;
  `WithOnError` is not told. One consumer reports losses even with a callback that only writes to
  a map, with `GOMAXPROCS` at 2 or less, and opened a second connection with its own client to
  avoid it (their report; not reproduced here, so start there). Offer delivery that drops nothing,
  additively (discovery already has it internally, `subscribeInline`, where a slow callback holds
  back receiving and must not wait on the same connection), and report drops to `WithOnError`.
- **HTTP `Subscribe` goes silent when the WebSocket drops:** the shared connection is replaced only
  by the next `Watch`; existing subscriptions are not restored and nothing reports it. Re-subscribe
  on reconnect and report the gap to `WithOnError`. Found by reading the code; reproduce first.
- **Siren `command_off_template` is ignored**, so with only that option set `TurnOff` sends the raw
  payload instead of refusing. Found by reading the code; reproduce first.
- **Concurrent `Subscribe` calls:** the subscription list is copied before the update lock is
  taken, so an older copy applied last could drop a newer subscription. Found by reading the code;
  reproduce first.
- **State topics shared between entities:** a second entity on the same topic, or a config change
  that moves only some topics, misses the retained value. This needs a client-wide last value per
  topic. State trackers are also never released; counting their users would allow it.
- **An authenticator that fails connects anonymously over MQTT 3.1.1:** paho.mqtt.golang's
  credentials provider cannot return an error, so `conn_v311.go` logs it and sends no credentials;
  a broker that admits anonymous clients then accepts the connection under the wrong identity.
  MQTT 5.0 fails the attempt instead. Make 3.1.1 fail it too (for example from a
  `CustomOpenConnectionFn`), with an end-to-end test against Mosquitto's anonymous listener.
- **`waterheater.Attributes.IsAwayModeOn` is never filled:** Home Assistant sends `away_mode` as
  `"on"` or `"off"`.

## 2. Values the types let you leave out

- **Required service parameters are options.** `mediaplayer`'s `VolumeSet(ctx)` compiles without
  a volume. Required fields should be arguments. This changes signatures, so it waits for a major
  version unless done by adding methods.
- **Services skipped for needing parameters** (camera `snapshot`, `play_stream`, `record`; vacuum
  `send_command`; fan `oscillate`; water heater away mode) depend on the entry above.
- **Services that return data** (`get_forecasts`, `get_events`, `get_items`, …) have no typed
  method; use `CallServiceForResponse`.

## 3. Not decoded or not offered over MQTT

- **Re-authentication (MQTT 5.0 §4.12.1) is not offered:** enhanced authentication runs at each
  connect only; a long-lived session whose credentials rotate cannot renew them without
  reconnecting. paho has `ConnectionManager.Authenticate`; expose it, tested against EMQX.
- **A broker that fails enhanced authentication's proof on a reconnect is only logged:** the
  first `Connect` returns the error, but after a later reconnect the connection stops with an
  `Error` log and nothing reaches `WithOnError` or `Client.Err()`.
- **A refusal that cannot change is retried until `Connect`'s context ends:** a bad password or a
  refused certificate costs the caller its whole timeout. Return as soon as the broker refuses
  with a reason that a retry cannot fix, keeping the retry for network errors.

- The vacuum, update and event JSON state documents; light color modes and the `json` and
  `template` schemas; notify messages; infrared commands; camera and image bytes.

## 4. Tracking Home Assistant

- **The nightly drift check does not see new services:** the extractor does not start Home
  Assistant, so run `make services-catalog` too. Make the nightly job do it.
- **Not run against a real Home Assistant:** state and service calls of `ai_task`,
  `assist_satellite`, `remote`, `todo` and `tts`, which the test setup has no entity for.
- **REST and WebSocket coverage** is checked only for the components listed in the extractor.
- The root package's hand-written device, availability and origin structs are not compared with
  core's nested schemas, and some of its enums may now be unused.

## 5. Documentation

- **Fields listed without a description** (counted on the site, 2026-11-30): 327 of 1133 discovery
  options, 40 of 224 attributes and all 75 fields of the other structures. Mostly options common to
  every platform (`name`, `unique_id`, `device`, `origin`, `icon`, `group`, `availability`,
  `default_entity_id`, the JSON attribute pair), so a few facts about what the runtime and a served
  device do with them close most of it. Write them from this library's behaviour or core's
  Apache-2.0 strings, never from home-assistant.io. The completeness test checks that a name is on
  its page, not that it is described: make it hold the descriptions too.
- **The hand-written packages are thinly documented:** `ha.Template`, `ha.ObjectRef`,
  `ha.DeviceDetails`, `ha.DeviceOrigin` and `ha.MQTTDiscoverySchema` have no doc comment, nor do
  many types and methods of `api`. The site has no reference pages for these packages and links to
  pkg.go.dev.
- **The site describes `main`, not the latest release:** it is published on every merge, while
  `go get` installs the newest tag. Once `main` adds API, mark what is not released yet, or publish
  from tags.

## 6. Housekeeping

- `golangci-lint` with the `integration` tag reports unchecked errors in test files; CI does not
  lint with it.
- `mqtttest` can reject a `SUBSCRIBE` with `0x91 Packet identifier in use` while retained QoS 1
  messages are unacknowledged, which a user of the package could see as a flaky test.
- `mqtttest` can deliver a retained message twice to a new subscription: mochi sends the SUBACK
  before it replays retained messages, so one published in between arrives live and replayed.
  `internal/wirecontract` waits for a marker of its own; the package could offer that to its users.
- The discovery burst test runs on the in-process broker only.
