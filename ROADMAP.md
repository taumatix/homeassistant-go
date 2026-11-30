# Roadmap

Ordered by how much each entry limits a real deployment: defects that act wrongly or silently
first, then things a deployment cannot do, then ergonomics.

## 1. Commands and state that can act wrongly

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

## 5. Housekeeping

- `golangci-lint` with the `integration` tag reports unchecked errors in test files; CI does not
  lint with it.
- `mqtttest` can reject a `SUBSCRIBE` with `0x91 Packet identifier in use` while retained QoS 1
  messages are unacknowledged, which a user of the package could see as a flaky test.
- `mqtttest` can deliver a retained message twice to a new subscription: mochi sends the SUBACK
  before it replays retained messages, so one published in between arrives live and replayed.
  `internal/wirecontract` waits for a marker of its own; the package could offer that to its users.
- The discovery burst test runs on the in-process broker only.
