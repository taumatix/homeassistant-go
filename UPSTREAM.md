# Upstream

This library is bound to Home Assistant core and its wire behaviour, an icon set, a
test-harness image pair and two MQTT client libraries. This file says which versions it was
built and checked against.

```yaml
- name: home-assistant-image
  kind: literal
  value: "ghcr.io/home-assistant/home-assistant:2026.11.3"
  checked: 2026-11-30
  note: >-
    the Home Assistant the integration suite runs against
    (internal/test/testdata/homeassistant/Dockerfile; docker-compose.yaml and container.sh name
    the same tag, and a test holds them to it). api/testdata/services.json is a dump of
    /api/services from this version (`make services-catalog`), which the generator reads
    for services. Exercised by the CI
    `integration` job (docker compose) and locally with `internal/test/testdata/container.sh`
    (Apple `container`). The nightly `integration-stable` job runs the suite against the moving
    `stable` tag, so a new release is noticed without gating pull requests. The date records
    the pin check, not a green run: see the CI history.

- name: home-assistant-core
  kind: literal
  value: "home-assistant/core 2026.11.3, read from ghcr.io/home-assistant/home-assistant:2026.11.3"
  checked: 2026-11-30
  note: >-
    the source of the generator's spec (internal/gen/spec/core/, written by `make fetch-spec`;
    its manifest.json records the image digest and the version, and a test holds that version
    to the image pin): entity attributes, state, enums and feature flags, MQTT discovery
    schemas, tables and platform wiring, REST views, WebSocket commands, and core's English
    strings (Apache-2.0). The nightly `spec-drift-stable` job re-extracts from the `stable`
    image and fails on a difference. Two things are written by hand from core's code and are
    not covered by it: how a discovery payload is read (mqtt/expand.go and
    mqtt/discovery_store.go, from components/mqtt/{discovery,schemas,entity}.py, citing
    their functions) and the curation in internal/gen/curate. Re-read them when moving the pin.

- name: mosquitto-image
  kind: literal
  value: "eclipse-mosquitto:2"
  checked: 2026-12-05
  note: >-
    the broker the integration suite runs against (internal/test/testdata/mosquitto/Dockerfile),
    resolving to Mosquitto 2.1.4 on 2026-12-05: anonymous and password on 1883, mutual TLS and a
    password on 8883, mutual TLS alone on 8884, from mosquitto.conf and the test PKI in certs/

- name: emqx-image
  kind: literal
  value: "emqx/emqx:5.8.9"
  checked: 2026-12-05
  note: >-
    the broker side of MQTT 5.0 enhanced authentication (SCRAM-SHA-256 and SCRAM-SHA-512), which
    Mosquitto lacks without a plugin; two instances, one per algorithm
    (internal/test/testdata/docker-compose.yaml and container.sh, internal/test/emqx.go). Its
    SCRAM flow was read from emqx_utils_scram.erl and emqx_channel.erl on EMQX master. 5.8.9 is
    the newest tag before EMQX moved to the Business Source License 1.1 in 5.9.0; only the tests
    run it, nothing of it ships

- name: rfc7677
  kind: literal
  value: "RFC 7677 §3, the SCRAM-SHA-256 example exchange"
  checked: 2026-12-05
  note: >-
    copied from https://www.rfc-editor.org/rfc/rfc7677.txt into mqtt/enhanced_auth_test.go, which
    asserts the client produces it byte for byte

- name: mdi-icons
  kind: literal
  value: "Material Design Icons 7.4.47, as shipped in the Home Assistant image (hass_frontend/static/mdi)"
  checked: 2026-11-30
  note: >-
    only the icon names are read, into internal/gen/spec/core/icons.json, the source of
    icons/icons.go. It moves with the image pin.

- name: paho-golang
  kind: go-module
  module: github.com/eclipse/paho.golang
  version: v0.24.0
  checked: 2026-11-27
  note: the MQTT 5 client (autopaho)

- name: paho-mqtt-golang
  kind: go-module
  module: github.com/eclipse/paho.mqtt.golang
  version: v1.5.2
  checked: 2026-12-05
  note: >-
    the MQTT 3.1.1 client, used for brokers that do not speak 5 (WithProtocolVersion(V311)).
    mqtt/conn_v311_auth.go fails an attempt whose authenticator failed from the three places
    v1.5.2 reaches the network (its net.Dialer, the websocket proxy function, the TLS handshake;
    netconn.go and websocket.go). Re-read those two files when moving this pin: a new dial path
    would connect without credentials again, and the end-to-end test covers tcp and ws only

- name: xdg-go-scram
  kind: go-module
  module: github.com/xdg-go/scram
  version: v1.4.0
  checked: 2026-12-05
  note: the SCRAM client behind mqtt.SCRAMSHA256 and mqtt.SCRAMSHA512 (Apache-2.0)
```

## What each pin means

**The Home Assistant image** fixes the behaviour the REST types are verified against: the
integration tests assert that re-marshaling every parsed response reproduces the raw JSON byte
for byte, so a Home Assistant release that adds a field breaks that test before it breaks a user.

**Home Assistant core** is the only source of the generated code, together with the service
dump. Nothing is taken from the documentation website, whose license (CC BY-NC-SA 4.0) this
library cannot carry.

**MDI** only feeds the icon constants.

**paho** and **xdg-go/scram** are in the shipped build, not only the tests. **EMQX** only runs in
the tests.
