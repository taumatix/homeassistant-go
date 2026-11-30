# CLAUDE.md

homeassistant-go is a Go client for Home Assistant: REST, WebSocket and MQTT discovery, with one
generated package per entity domain under `domains/`. Module
`github.com/taumatix/homeassistant-go`, root package `ha`, Apache-2.0. Public API changes are
additive.

Read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) first. Its rule: **generate declarations, write
behaviour by hand.** If a template needs an `if` about behaviour, the behaviour belongs in
`entity/` or `mqtt/`. Planned work is in [ROADMAP.md](ROADMAP.md), upstream pins in
[UPSTREAM.md](UPSTREAM.md).

## Build

```
make test            # unit tests, no containers
make integration     # real Home Assistant + Mosquitto (build tag `integration`); CI runs it on every PR
make generate        # go generate ./...: domains/, icons/ and the docs/ site (offline)
make generate-check  # CI: committed output matches its inputs
make fetch-spec      # re-read internal/gen/spec/core from Home Assistant's image
make spec-drift      # CI nightly, against `stable`
make services-catalog  # re-take api/testdata/services.json from the pinned Home Assistant
make extract-test    # the extractor's rules
make docs-links      # fetch every page the site links to (network)
```

The site (https://homeassistant-go.taumatix.dev) is committed under `docs/`: `go generate ./...`
writes its pages from `internal/docsite`, and `pages.yml` publishes `docs/` as committed on
`main`, building nothing. Never edit a
generated page; after changing a guide, template or example, generate and commit. The reference
pages come from the generated code, guide code from `internal/docsite/examples`, which the tests
run. Never write code or an external anchor into a guide from memory. `docs/assets/` is edited by
hand: `style.css` and `site.js` are copies of taumatix.dev's, docs-only rules go in `docs.css`.
`docs/go.mod` keeps the site out of the module zip; leave it.

Without Docker, `eval "$(internal/test/testdata/container.sh up)"` starts Home Assistant and
Mosquitto with Apple `container`; run `make integration`, then `container.sh down`. The container
CLI and its API server must be the same version (`container system status`).

## Moving to a new Home Assistant

Change the image tag (UPSTREAM.md lists where), run `make fetch-spec` and `make services-catalog`,
read both diffs, then `make generate`. `fetch-spec` does not see new services; `services-catalog`
does. Generation fails on anything it cannot place; answer it in `internal/gen/curate`, with the
reason. Never commit documentation pages or copy their prose: home-assistant.io is not under a
licence this library can include.

## Verification

`internal/wirecontract` records what every domain method puts on a real broker and an HTTP fake.
A diff is a behaviour change: read it before `-update`, and say why in the PR. A new domain needs a
line in its adapter table.

## Traps

1. **`WithDiscoveryPrefix` moves only discovery topics.** Device topics follow `WithTopicRoot`,
   which applies to devices announced afterwards.
2. **Actions of an entity may share one command topic**, so `mqtt.Trigger` fires only for its own
   payload.
3. **`Connect`'s ctx bounds only the dial.** The connection lives until `Close(ctx)`.
4. **State QoS, retain and availability payloads follow the config.** A config with `ExpireAfter`
   should report with `mqtt.StateRetained(false)`.
5. **A NATS broker refuses the 64th QoS 1 subscription silently** (SUBACK `0x80`): about 63 plain
   subscriptions per session. `Client.WatchSubscriptionBudget` warns first.
6. **A failed re-subscribe is retried and visible** through `WithLogger`, `WithOnError` and
   `Client.Err()`. Filters refused for good are dropped from the loop.
7. **`Subscribe` waits for the SUBACK at most `SubscribeTimeout`** (default 10s).
8. **Callbacks are queued:** one worker and a 256-message drop-oldest queue per subscription.
   Discovery is not: it runs on the receive path, so it must stay quick and never call the
   broker. For the same reason no lock `dispatch` takes may be held while waiting for a SUBACK.
9. **Object and node ids must match `^[a-zA-Z0-9_-]*$`.**
10. **`WithWill` and `WithProtocolVersion`:** `V311` is what NATS's MQTT gateway needs.
11. **No device-level API.** Reuse one `ha.MQTTDeviceDetails` value so Home Assistant groups the
    entities.
12. **`entity.Transport` and `entity.Link` are implemented by users**, so they never gain methods;
    add an optional interface instead. `mqtt/mqtttest` and `api/apitest` are exported too: keep
    them additive and free of domain imports.

Tests against a fake miss what a real broker and a real Home Assistant show. Prefer end-to-end
tests.
