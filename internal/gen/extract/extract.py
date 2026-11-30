"""Read the generator's spec out of Home Assistant core by importing it.

Run inside the Home Assistant image by internal/gen/extract/run.sh (`make
fetch-spec`); it needs nothing the image does not ship. It writes JSON under
/out, which is committed as internal/gen/spec/core/.

It reads declarations, annotations, syntax trees and core's own strings. There
is no code per entity domain. Whatever it cannot read it names, and it then
writes nothing: a change in core must be looked at, never skipped.
"""

from __future__ import annotations

import importlib
import json
import os
import pathlib
from typing import Any

import hass_frontend
from homeassistant.components.mqtt import util as mqtt_util
from homeassistant.const import Platform, __version__
from homeassistant.helpers.http import HomeAssistantView

import domains
import shapes

OUTPUT = pathlib.Path("/out")

# The components whose HTTP views are the REST API the library covers.
REST_COMPONENTS = ("api", "history", "logbook.rest_api", "calendar", "camera", "config.core")
HTTP_METHODS = ("delete", "get", "patch", "post", "put")

# The modules registering the WebSocket commands the library covers: the
# WebSocket API itself. Other integrations register commands for the frontend.
WEBSOCKET_MODULES = ("homeassistant.components.websocket_api.commands",)


def attribute(module: str, name: str) -> Any:
    """Return module.name, failing with both names when core no longer has it."""
    loaded = importlib.import_module(module)
    if not hasattr(loaded, name):
        raise SystemExit(f"{module} no longer declares {name}")
    return getattr(loaded, name)


def string_list(module: str, name: str) -> list[str]:
    """Return a non-empty collection of strings (or string enums), in order."""
    values = attribute(module, name)
    if not isinstance(values, (list, tuple)) or not values:
        raise SystemExit(f"{module}.{name} is not a non-empty list: {type(values).__name__}")
    for value in values:
        if not isinstance(value, str):
            raise SystemExit(f"{module}.{name} holds a {type(value).__name__}: {value!r}")
    return [str(value) for value in values]


def string_table(module: str, name: str) -> dict[str, str]:
    """Return a non-empty mapping of strings to strings."""
    table = attribute(module, name)
    if not isinstance(table, dict) or not table:
        raise SystemExit(f"{module}.{name} is not a non-empty dict: {type(table).__name__}")
    for key, value in table.items():
        if not isinstance(key, str) or not isinstance(value, str):
            raise SystemExit(f"{module}.{name} has a non-string entry: {key!r}: {value!r}")
    return {str(key): str(value) for key, value in table.items()}


def mqtt_discovery() -> dict[str, Any]:
    """The tables MQTT discovery payloads are read with."""
    abbreviations = "homeassistant.components.mqtt.abbreviations"
    constants = "homeassistant.components.mqtt.const"
    return {
        "abbreviations": string_table(abbreviations, "ABBREVIATIONS"),
        "deviceAbbreviations": string_table(abbreviations, "DEVICE_ABBREVIATIONS"),
        "originAbbreviations": string_table(abbreviations, "ORIGIN_ABBREVIATIONS"),
        # Options a device-based payload sets for all of its components.
        "sharedOptions": sorted(string_list("homeassistant.components.mqtt.schemas", "SHARED_OPTIONS")),
        # What a component of a device-based payload may be, and which of
        # those are entities (and so need a unique_id).
        "supportedComponents": sorted(string_list(constants, "SUPPORTED_COMPONENTS")),
        "entityPlatforms": sorted(string_list(constants, "ENTITY_PLATFORMS")),
    }


def option_descriptions() -> dict[str, str]:
    """Core's descriptions of MQTT options, from the strings of the MQTT
    configuration dialog. An option described differently in two places has no
    one description."""
    found: dict[str, set[str]] = {}

    def walk(node: Any) -> None:
        if isinstance(node, dict):
            for key, value in node.items():
                if key == "data_description":
                    for option, text in value.items():
                        found.setdefault(option, set()).add(text)
                else:
                    walk(value)

    walk(domains.strings("mqtt").get("config_subentries", {}))
    # A text with a placeholder only makes sense inside the dialog.
    return {
        option: next(iter(texts))
        for option, texts in found.items()
        if len(texts) == 1 and "{" not in next(iter(texts))
    }


def services_strings(kind: str) -> dict[str, str]:
    """Core's one-line description of each service of a component."""
    services = domains.strings(kind).get("services", {})
    return {
        name: text["description"]
        for name, text in sorted(services.items())
        if "description" in text
    }


def shaper() -> shapes.Shapes:
    # The topic validators are cached wrappers, which hide their names.
    cached = {
        id(getattr(mqtt_util, name)): f"homeassistant.components.mqtt.util.{name}"
        for name in ("valid_publish_topic", "valid_subscribe_topic")
    }
    return shapes.Shapes(lambda validator: cached.get(id(validator)))


def entity_domains(problems: list[str]) -> dict[str, dict[str, Any]]:
    """Every entity platform of core, and the MQTT platforms which are not."""
    platforms = sorted({str(platform.value) for platform in Platform})
    texts = option_descriptions()
    typed = shaper()
    found = {}
    for kind in platforms + sorted(domains.EXTRA_PLATFORMS):
        reader = domains.Domain(kind, problems)
        domain: dict[str, Any] = {"kind": kind}
        entity = reader.entity() if kind in platforms else None
        if entity is not None:
            domain["entity"] = entity
        elif kind in platforms:
            problems.append(f"{kind}: an entity platform without an entity class")
        mqtt = reader.mqtt(texts, typed)
        if mqtt is not None:
            domain["mqtt"] = mqtt
        described = services_strings(kind)
        if described:
            domain["serviceDescriptions"] = described
        found[kind] = domain
    check_platforms(found, problems)
    for stale in domains.UNREAD_WRITES.unused():
        problems.append(f"UNREAD_WRITES lists {stale!r}, which core no longer writes")
    return found


def check_platforms(found: dict[str, Any], problems: list[str]) -> None:
    """Fail on an MQTT platform no domain read."""
    for component in string_list("homeassistant.components.mqtt.const", "SUPPORTED_COMPONENTS"):
        kind = "device_trigger" if component == "device_automation" else component
        if "mqtt" not in found.get(kind, {}):
            problems.append(f"{component}: MQTT supports it, but no schema was read")


def rest_endpoints(problems: list[str]) -> list[str]:
    found = set()
    for component in REST_COMPONENTS:
        module = importlib.import_module(f"homeassistant.components.{component}")
        views = [
            view
            for view in vars(module).values()
            if isinstance(view, type)
            and issubclass(view, HomeAssistantView)
            and view.__module__ == module.__name__
            # A base class of views has no URL of its own.
            and isinstance(getattr(view, "url", None), str)
        ]
        if not views:
            problems.append(f"{module.__name__} registers no HTTP view")
        for view in views:
            for url in [view.url, *view.extra_urls]:
                path = url.replace("{", "<").replace("}", ">")
                for method in HTTP_METHODS:
                    if hasattr(view, method):
                        found.add(f"{method.upper()} {path}")
    return sorted(found)


def websocket_commands(problems: list[str]) -> list[str]:
    found = set()
    for name in WEBSOCKET_MODULES:
        module = importlib.import_module(name)
        commands = [
            function._ws_command
            for function in vars(module).values()
            if callable(function) and hasattr(function, "_ws_command")
        ]
        if not commands:
            problems.append(f"{name} registers no WebSocket command")
        found.update(commands)
    return sorted(found)


def icons() -> dict[str, Any]:
    """The Material Design Icon names the frontend ships."""
    directory = pathlib.Path(hass_frontend.__file__).parent / "static" / "mdi"
    metadata = json.loads((directory / "iconMetadata.json").read_text(encoding="utf-8"))
    names: set[str] = set()
    for part in metadata["parts"]:
        chunk = json.loads((directory / f"{part['file']}.json").read_text(encoding="utf-8"))
        names.update(chunk)
    if not names:
        raise SystemExit(f"{directory} names no icon")
    return {"version": metadata["version"], "names": sorted(names)}


def write(name: str, value: Any) -> None:
    """Write value as stable, indented JSON, so that diffs are readable."""
    text = json.dumps(value, indent=2, sort_keys=True, ensure_ascii=False)
    path = OUTPUT / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text + "\n", encoding="utf-8")


def main() -> None:
    problems: list[str] = []
    found = entity_domains(problems)
    api = {"rest": rest_endpoints(problems), "websocket": websocket_commands(problems)}
    if problems:
        listed = "\n  ".join(problems)
        raise SystemExit(f"cannot read all of Home Assistant {__version__}:\n  {listed}")
    # A platform core removed must not leave its file behind.
    for stale in (OUTPUT / "domains").glob("*.json"):
        stale.unlink()
    for kind, domain in found.items():
        write(f"domains/{kind}.json", domain)
    write("api.json", api)
    write("icons.json", icons())
    write("discovery.json", mqtt_discovery())
    write(
        "manifest.json",
        {
            # Which image the files were read from; run.sh knows, Python cannot.
            "image": os.environ["HA_IMAGE"],
            "digest": os.environ["HA_IMAGE_DIGEST"],
            "homeAssistantVersion": __version__,
        },
    )


if __name__ == "__main__":
    main()
