# Architecture

## What the project has to do

1. Talk to Home Assistant over REST, WebSocket and MQTT.
2. Offer a typed API for each entity domain (47), both to **control** entities (over HTTP or
   MQTT, through the same calls) and to **serve** them (an MQTT discovery device).
3. Follow Home Assistant as it changes: the surface comes from Home Assistant core itself and
   its `/api/services` catalog, and drift has to be visible in review.
4. Be testable by its users without a Home Assistant.
5. Stay readable and maintainable, in both the generator and the code it produces.

## The rule

**Generate declarations; write behaviour by hand.** A generated file says *what* a domain is: its
types, which config key a method publishes to, which service it calls, how a state topic decodes.
*How* any of that happens is ordinary Go, in one place, with its own tests.

## Layout

```
.                 ha        shared wire types (Template, Icon, device details, ObjectRef)
entity/                     the transport-neutral runtime: Transport, Handle, Command, state decoding
api/                        HTTP transport: REST and WebSocket. No domain knowledge, no generated code
mqtt/                       MQTT transport: client, discovery, the device core. No domain knowledge
domains/<domain>/           one package per entity domain, fully generated
mqtt/internal/abbreviations/  generated: the discovery tables, data only
icons/                      generated: the Material Design Icon names
cmd/generate
internal/gen/
  extract/                  Python run inside the Home Assistant image: core -> spec
  spec/                     what upstream says: Go types, and the committed JSON under core/
  curate/                   what core does not say
  model/                    spec + services + curation -> typed model; every drift check lives here
  emit/                     model -> Go; templates hold no decisions
```

Imports only point down this list: `domains/*` → `mqtt` → `entity` → `ha`; `api` → `entity` → `ha`.
Transports never import a domain, so adding a domain touches no hand-written transport code.

## The pipeline

```
ghcr.io image --make fetch-spec--> spec/core/**.json
spec/core + api/testdata/services.json + curate --make generate--> domains/, icons/, mqtt/internal/, docs/
running Home Assistant --make services-catalog--> api/testdata/services.json
```

`fetch-spec` and `services-catalog` are the only steps that read upstream. Their results are
JSON diffs saying what Home Assistant changed, reviewed like code. `generate` is offline and
reads only committed files.

Nothing is read from the documentation website. It is licensed CC BY-NC-SA 4.0, which this
Apache-2.0 library cannot carry. Doc comments are built from facts (key, required, default,
allowed values), core's own English strings (Apache-2.0), template text and a `See:` URL.

REST and WebSocket methods are hand-written. `api/coverage_test.go` fails when core registers
an HTTP view (in `api`, `history`, `logbook`, `calendar`, `camera` or `config.core`) or a
command (in `websocket_api`) that is neither covered by a method nor listed with a reason.
Commands other integrations register are outside that list, and so outside the check.

### The extractor

`internal/gen/extract/extract.py` imports Home Assistant in the pinned image (Apple
`container`, else docker). It does not start Home Assistant. It has no code per domain.

| Module | Reads | Needs Home Assistant |
|---|---|---|
| `shapes.py` | a config validator into a spec type; `LEAVES` is the one table | no |
| `annotations.py` | a Python type annotation into a spec type | no |
| `sources.py` | syntax trees: which property a state attribute is read from, and what an MQTT platform does with its options | no |
| `domains.py` | one domain, from its entity classes and MQTT module | yes |
| `extract.py` | the platform list, REST views, WebSocket commands, icons, discovery tables | yes |

For each entity platform of `homeassistant.const.Platform`, plus `tag` and `device_trigger`:

- **Attributes** are the members of the component's `*StateAttribute` and
  `*CapabilityAttribute` enums, plus every key its `state_attributes` and
  `capability_attributes` methods set.
- **An attribute's type** is the annotation of the property named like the wire key (or
  `native_<key>`). Failing that, of what the code reads to set it, followed through local
  variables, helper calls and `PROP_TO_ATTR` tables. Failing that, of the property named like
  the enum member. A formatted time, or a choice between two string constants, is text.
- **The state** records which properties `state` reads, its enum, and whether it is on/off.
- **Enums** are the component's `StrEnum`s and `IntFlag`s. A flag's bit is its value.
- **MQTT options** come from walking each discovery schema by its attributes (core replaced
  voluptuous with another library, so nothing is tested with `isinstance`). A tagged union
  (light: basic, json, template; infrared: emitter, receiver) yields named variants.
- **Wiring** is read from the platform's syntax tree: `add_subscription(KEY, callback,
  {"_attr_x"})` says which topic updates which attribute; the options an `async_<method>`
  uses say which topic a service publishes to; `self._attr_x = config[KEY]` is a seed, and
  `config.get(A) or config[B]` makes B the fallback of A (switch: `state_on`, else
  `payload_on`). What a state topic says follows those fallbacks, on both sides of MQTT, and
  generation fails for a recorded fallback no generated setting applies.
- **Descriptions** are core's `translations/en.json`. Translated states of a text attribute
  are recorded as its built-in values.

A validator no rule types, a topic subscription that is not a constant, an interface
annotation that cannot be evaluated or an MQTT component with no schema is named, and the run
writes nothing. So is anything the reading would otherwise pass over: a part of a discovery
schema which is neither a mapping, a nested schema, `All` nor a check listed in
`shapes.CHECKS`, and a write in an attribute method whose keys the syntax does not show
(`update(self._more())`, `data[self.key] = …`) unless `domains.UNREAD_WRITES` gives the reason
no attribute is lost. An attribute no rule can type is written as `unresolved` with the reason, and
a structure with such a field as `notOnTheWire`; generation then fails until curation
decides. Left out by rule: integer enums (typed `int`), the `*Attribute`, `*Service` and
`*ServiceArgument` enums (they name keys, not values), `*ExtraStoredData` structures (state
an entity restores for itself), and structures that no public member of the entity returns
and no attribute uses.

Its limit: a subscription whose attribute set is computed (climate's three setpoint topics)
records no attribute, and the model falls back to matching names. Wiring is read from code,
so core can restructure it in a way that reads as less, not as an error. The committed diff
and the model's refusals are what show that.

`make extract-test` runs the three standard-library modules against fakes, including each
refusal; it needs no Home Assistant, so CI runs it with the runner's Python. `domains.py` and
`extract.py` are checked by what they wrote: `internal/gen/spec/*_test.go` assert facts known
from core, and that every attribute in a live capture (`api/testdata/states.json`) was
extracted. `make spec-drift`, nightly against `stable`, re-extracts and fails with the diff.

### Services

Services still come from the dump of a running Home Assistant's `GET /api/services`. Whether
a service targets an entity and whether it answers with data are set when an integration
registers it at runtime; `services.yaml` does not say the latter, and the extractor does not
start Home Assistant. Core's one-line service descriptions come from the spec. The nightly
drift check therefore does not see a new service; the nightly integration run against
`stable` does not either. `make services-catalog` does.

### What the model derives

- A Go type from the spec's small type grammar (`model/types.go`). A union is `any`, except
  that dates and text together are `string`.
- An attribute's Go name from its property (without `native_`), its JSON tag from the wire key.
- An **open enum** from an attribute's translated values (climate `FanMode`): a value outside
  the list is kept, not turned into `Unknown`.
- What each service does over MQTT, tried in this order: `turn_on`/`turn_off` with
  `payload_on` and `payload_off` are the power topic; a `payload_<verb>` option binds the
  command topic; `set_x` and `select_x` are setters, on the topic named after them, else the
  only one core's method uses, else `command_topic` for a lone value; a
  `<service>_command_topic` publishes the service's name.
- Each setter's state topic, by its name, else by the attribute core says a topic updates.
- Which topic carries the entity state, and whether it reads on/off, lowercased or verbatim.
- Payloads from the schema's defaults; seeds from the wiring and from matching names;
  default topics for options core requires.
- Services that only answer with data, or target no entity, get no method; the package
  documentation names them.

A boolean set over configurable on/off payloads (fan oscillation) is not decoded and has no
setter. A `set_x` service for such a boolean needs a `SkipServices` reason.

`model/derive.go` is the whole data flow. Each step is given the services still without a role
and the topics already taken, and returns what it decided; no step changes what another
decided. `model/outcomes.go` then reads only those results and requires exactly one outcome for
every service in the catalog (a setter, an action, or left out with a reason) and for every
topic option in core's schema (a command, a state, the runtime's, or left out with a reason).
A rule added to a step cannot lose a service or a topic: forgetting to return it fails the
build.

### Curation

`curate/domains.go` is one map. A domain with nothing to decide has no entry, so a new domain
of the usual shape needs no code in the generator or in curation
(`model/model_test.go`, with a synthetic domain whose generated package must compile). What
is in it:

| Entry | Why core cannot say it |
|---|---|
| `Attributes` | a few attributes have no annotation anywhere |
| `PayloadDefaults` | lock, valve, update and scene options with no schema default |
| `ServiceFields` | selectors are frontend widgets without a value type (`media`, `object`) |
| `SkipStructs` | the reason a structure holding bytes or a Python object is left out |
| `NoServices`, `NoDevice` | why something is absent |
| `SkipServices`, `IgnoredTopics`, `Notes` | what the library does not offer yet |
| `Setters`, `ReplacedTopics` | climate's temperature range: one core method, two topics, no parameter names |
| `DeviceGates`, `DeviceSkip`, `DeviceOptions` | how a served device behaves: this library's choices |
| `DefaultTopics` | requirements core checks across options, and the camera's topic name |

`curate/rules.go` types service selectors; `curate/gotype.go` is the Go type vocabulary.

## MQTT discovery, read side

Home Assistant accepts abbreviated option names, a `~` topic base and one payload for a whole
device. A controller has to read what any other integration announces, so:

- `mqtt/expand.go` is core's reading of a payload, hand-written, over the generated tables.
  `ExpandDiscoveryConfig` and `ExpandDeviceDiscovery` are public, and are how a caller turns a
  short payload into something a domain `Config` can unmarshal. `Config` has no custom
  `UnmarshalJSON`: one device payload is many configs, which no unmarshal method can express.
- `mqtt/discovery_store.go` holds only full forms, so nothing above it knows the short ones.
  It is one store per client: a device payload announces several components, and the broker
  sends a retained message only when its filter is first subscribed.
- As in core, an entity belongs to the topic that announced it until that topic removes or
  releases it. One thing differs: the store remembers what a second topic announced, and hands
  it over on release. A migration's two messages arrive on different subscriptions, which are
  not ordered with each other.
- The broker sends a retained config once, so discovery may drop none: unlike `Subscribe`
  callbacks, which sit behind a bounded drop-oldest queue, the store is updated on the
  connection's receive path. Receiving waits for it, which bounds what a burst takes in memory.
- Publishing uses the full form only.

## Completeness

Nothing upstream offers is dropped silently. The domains are core's entity platforms plus the
MQTT-only components. Generation (and so `go test`) fails when:

| Upstream has | and |
|---|---|
| a domain | it has neither entity nor MQTT platform, and is not in `curate.Unsupported` with a reason |
| an attribute without a type | no `Attributes` entry |
| a structure that cannot travel | no `SkipStructs` entry |
| a spec type | the model has no Go type for it |
| a flag | its value is not a single bit |
| a payload option in use | neither core nor `PayloadDefaults` gives a default |
| a command topic | nothing names its use, and it is not ignored with a reason |
| a state topic | no attribute can be found for it, and it is not ignored |
| a service data field | its selector has no type, or no setter parameter carries it, and it is not curated |
| no services for an entity domain | no `NoServices` |
| an MQTT domain without an entity | no `NoDevice` |

The reverse also fails: curation that matches nothing, a curated type or payload core now
gives, and two emitted identifiers that would collide.

## A domain package

```go
light := light.Get(apiClient, "kitchen")      // or light.Get(mqttClient, "kitchen")
err := light.TurnOn(ctx, light.BrightnessPct(80))

dev, err := climate.NewDevice(ctx, mqttClient, "hvac", climate.WithName("Living room"))
dev.OnHVACModeCommand(func(ctx context.Context, mode climate.HVACMode) error { ... })
err = dev.ReportCurrentTemperature(ctx, 21.5)
```

Files: `types.go` (enums, attributes), `config.go` (MQTT discovery schema), `entity.go`
(controller), `device.go` (served entity). Domains without a controller or device omit those files.

`entity.Transport` is the one seam between a domain and a transport. `api.Client` and
`mqtt.Client` implement it. A user can implement it to fake Home Assistant in a unit test;
`mqtt/mqtttest` and `api/apitest` remain for wire-level tests. Because users implement it, the
interface does not grow within a major version: new capabilities arrive as optional interfaces.

## State decoding

Both transports produce an `entity.Snapshot` (state string plus attributes keyed by **Home
Assistant's wire names**), and one decoder turns it into the typed `State`. HTTP passes Home
Assistant's document through. MQTT builds the same document from the discovery config and the
state topics, using the declared `entity.Decoder` of each topic. The typed attribute structs
carry wire names in their JSON tags, so no per-domain alias step exists.

A discovery config is not typed on the way in, and integrations write numbers where core's
schema says string and the reverse. `entity/coerce.go` reads them as core's validators coerce:
`Config.String` spells a scalar as Python's `str()`, and each seed carries the type of the
attribute it fills, which generation derives. A seed which cannot be coerced is left out
rather than failing the whole state. A change which still does not decode goes to the Link's
optional `entity.DeliveryReporter`.

Over MQTT the client keeps one state tracker per entity, shared by every handle on it. It has
to: the broker sends a retained state only when a filter is first subscribed. A config
republished with the same state topics reconfigures that tracker; one which moves them starts
another, and a topic both follow is not sent again. Trackers are never released, so what they
hold grows with the entities followed, not with the handles taken. A subscription that fails
partway takes back the ones before it.

## The documentation site

`go generate ./...` writes it into `docs/`, beside the code, with the standard library only, so
the module gains no dependency. It is committed: a change to what readers see is reviewed as a
diff, the test which catches stale code catches stale pages, and `.github/workflows/pages.yml`
only uploads `docs/` as it is on `main`. The cost is larger diffs. The pages are rendered from the code of
the same run. The generator removes only what it owns there (`entities/`, `guides/` and the root
pages); the rest is hand-written. `docs/go.mod` keeps it all out of the module zip. An entity page is the generated package read with `go/doc`, plus what only the model
knows: the links, each command's transports, and each service left without a method (the ledger
in `model/outcomes.go`). The same ledger and derivation write the per-option and per-attribute
sentences into the doc comments (`model/crossref.go`), so pkg.go.dev says it too. A test fails
when an exported name has no anchor on its page. Guides are HTML fragments which quote tested Go.

Home Assistant's pages are linked by URL pattern; `curate.NoIntegrationPage` and
`NoDeveloperPage` record the ones it does not publish. `make docs-links` fetches them all.

## Verification

- `internal/wirecontract` records, for every method of every domain, what reaches a real MQTT
  broker and an HTTP fake. The domains v1 had were recorded from its code, so the rewrite is held
  to it; a diff there is a change in behaviour and has to be justified. The domains added since
  were recorded from the new code after review.
- Every attribute a real Home Assistant published (`api/testdata/states.json`) must be in the
  spec, apart from those single integrations add, and every captured state must decode into
  its domain's `Attributes`.
- The model's derivation rules and each request for a decision are tested on a synthetic domain.
- Runtime behaviour is unit-tested in `entity/` and `mqtt/`.
- `make integration` runs the suite against a real Home Assistant and Mosquitto.
- `make generate-check` fails when committed output differs from the generator's.

## Alternatives rejected

| Option | Why not |
|---|---|
| Keep the layout and tidy the generator | Behaviour would still live in templates and be copied per domain and per transport. A fix would still mean editing a template that has no unit test. |
| Generic runtime, but keep every domain in package `ha` | Fixes the duplication but leaves one godoc page of several hundred types, where every name carries its domain as a prefix (`ha.ClimateFanModeFanLow`, `mqtt.WithClimateFanModes`). |
| No generation; hand-write the domains | About 30 domains that follow upstream. Drift would become invisible. |
| Reflection over declarative descriptors | Gives up compile-time typed methods, which are the product. |
| Generate from YAML curation instead of Go | Curation refers to Go names and types; Go gives compile-time checking and needs no schema. |

## Costs accepted

- Importing a domain links `mqtt`, because the domain declares its device. HTTP-only programs
  carry the MQTT client in their binary.
- `switch` and `select` are Go keywords, so those packages are `switches` and `selects`.
  `date`, `datetime`, `text`, `image` and `time` can collide with other imports and need an alias
  where they do.
