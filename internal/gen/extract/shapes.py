"""Turn a config validator into a spec type.

Home Assistant describes every MQTT discovery option with a validator (from
voluptuous or its replacement), so validators are read by their attributes
(.schema, .validators, .type, .container), never by isinstance. LEAVES is the
one table mapping them to spec types; two rules combine them:

  All(a, b, ...)   the first member that has a type. The others refine a value
                   which already has one (a range, a cross-field check).
  Any(a, None)     a, nullable.

A validator that yields no type raises, naming it. This module needs only the
standard library, so its refusals are tested without Home Assistant.
"""

from __future__ import annotations

import enum
from collections.abc import Mapping
from typing import Any, Callable

# Spec types (docs/ARCHITECTURE.md lists the grammar). A leaf either is a type
# name, or REFINE: the validator checks a value without saying what it is.
REFINE = None

# Keyed by the validator's name: "<module>.<qualified name>" for functions and
# classes. Modules are those declaring the validator in Home Assistant.
LEAVES: Mapping[str, str | None] = {
    "builtins.str": "string",
    "builtins.int": "int",
    "builtins.float": "float",
    "builtins.bool": "bool",
    "homeassistant.helpers.config_validation.string": "string",
    "homeassistant.helpers.config_validation.boolean": "bool",
    "homeassistant.helpers.config_validation.positive_int": "int",
    "homeassistant.helpers.config_validation.template": "template",
    "homeassistant.helpers.config_validation.icon": "icon",
    "homeassistant.helpers.config_validation.url": "string",
    "homeassistant.helpers.config_validation.configuration_url": "string",
    "homeassistant.helpers.config_validation.is_regex": "string",
    "homeassistant.helpers.config_validation.temperature_unit": "string",
    "homeassistant.components.mqtt.util.valid_encoding": "string",
    "homeassistant.components.mqtt.util.valid_qos_schema": "int",
    "homeassistant.components.mqtt.util.entity_category_without_config": "string",
    "homeassistant.components.mqtt.util.valid_publish_topic": "publish-topic",
    "homeassistant.components.mqtt.util.valid_subscribe_topic": "subscribe-topic",
    # A mapping of duration units to numbers, any mix of them.
    "homeassistant.components.mqtt.schemas.valid_message_expiry_interval": "map[any]",
}

# Validators whose type is that of what they wrap or follow.
TRANSPARENT = {
    "probatio.validators.strings.Lower",
    "homeassistant.helpers.config_validation._deprecated_or_removed.<locals>.validator",
}

# The parts of a discovery schema, beside its mappings, which add no option:
# core's checks across options. Anything else may be hiding options, and fails.
CHECKS = frozenset(
    f"homeassistant.components.mqtt.{name}"
    for name in (
        "climate.valid_humidity_range_configuration",
        "climate.valid_humidity_state_configuration",
        "climate.valid_preset_mode_configuration",
        "cover.validate_options",
        "device_tracker.valid_config",
        "fan.valid_preset_mode_configuration",
        "fan.valid_speed_range_configuration",
        "humidifier.valid_humidity_range_configuration",
        "humidifier.valid_mode_configuration",
        "image.validate_topic_required",
        "number.validate_config",
        "sensor.validate_sensor_state_and_device_class_config",
        "text.valid_text_size_configuration",
        "vacuum.validate_clean_area_config",
        # Also fills in defaults, for options its schema declares.
        "valve._validate_and_add_defaults",
    )
)

# A list validator that names no element type. Every such option of core lists
# names (modes, options, preset modes), so the elements are strings.
BARE_LISTS = {"EnsureList"}

# Dict schemas that are a structure the library declares by hand, recognised by
# the keys they must have.
STRUCTURES: Mapping[str, frozenset[str]] = {
    "device": frozenset({"identifiers", "connections", "manufacturer"}),
    "origin": frozenset({"name", "sw_version", "support_url"}),
    "availability": frozenset({"topic", "payload_available", "payload_not_available"}),
}


class UnknownShape(Exception):
    """A validator the table has no type for."""


def qualified_name(validator: Any) -> str:
    """Name a function, class or validator object."""
    target = validator
    if not hasattr(target, "__qualname__"):
        target = type(validator)
    return f"{target.__module__}.{target.__qualname__}"


def describe(validator: Any) -> str:
    """Render a validator for an error message."""
    if isinstance(validator, list):
        return "[" + ", ".join(describe(item) for item in validator) + "]"
    if isinstance(validator, dict):
        return "{" + ", ".join(sorted(str(key) for key in validator)) + "}"
    members = getattr(validator, "validators", None)
    if members:
        return f"{type(validator).__name__}({', '.join(describe(m) for m in members)})"
    return qualified_name(validator)


class Shapes:
    """Types validators. known maps validator objects the caller can identify by
    identity (cached wrappers hide their names) to their LEAVES key."""

    def __init__(self, known: Callable[[Any], str | None] = lambda _: None):
        self._known = known

    def type_of(self, validator: Any) -> dict[str, Any]:
        """Return {"type": ..., "nullable"?: True, "values"?: [...]}."""
        found = self._type(validator)
        if found is None:
            raise UnknownShape(describe(validator))
        return found

    def _type(self, validator: Any) -> dict[str, Any] | None:
        known = self._known(validator)
        if known is not None:
            return self._leaf(known)
        if validator is None:
            return None
        if isinstance(validator, (str, int, float)) and not isinstance(validator, type):
            # A literal accepts that value only.
            return {"type": _scalar(validator), "values": [validator]}
        if isinstance(validator, list):
            return self._list(validator)
        if isinstance(validator, dict):
            return self._dict(validator)
        if isinstance(validator, type):
            return self._leaf(qualified_name(validator))
        kind = type(validator).__name__
        if kind == "Coerce":
            return self._coerce(validator.type)
        if kind == "In":
            values = _allowed(validator.container)
            return {"type": _scalar(values[0]), "values": values}
        if kind == "All":
            return self._all(validator.validators)
        if kind == "Any":
            return self._any(validator.validators)
        if kind in BARE_LISTS:
            return {"type": "list[string]"}
        if hasattr(validator, "schema") and validator.schema is not validator:
            return self._type(validator.schema)
        return self._leaf(qualified_name(validator))

    def _leaf(self, name: str) -> dict[str, Any] | None:
        spec_type = LEAVES.get(name, REFINE)
        return None if spec_type is REFINE else {"type": spec_type}

    def _coerce(self, target: Any) -> dict[str, Any] | None:
        if isinstance(target, type) and issubclass(target, enum.Enum):
            values = [_plain(member) for member in target]
            return {"type": _scalar(values[0]), "values": values}
        return self._leaf(qualified_name(target))

    def _all(self, members: Any) -> dict[str, Any] | None:
        members = list(members)
        for position, member in enumerate(members):
            found = self._type(member)
            if found is None:
                continue
            if found["type"] != "list[string]" or position + 1 == len(members):
                # A later member may name the values a first, wider one takes.
                return self._narrowed(found, members[position + 1 :])
            # All(EnsureList, [element]) names the element after the list.
            for later in members[position + 1 :]:
                if isinstance(later, list):
                    return self._list(later)
            return found
        return None

    def _narrowed(self, found: dict[str, Any], later: list[Any]) -> dict[str, Any]:
        for member in later:
            if type(member).__name__ == "In" and "values" not in found:
                return {**found, "values": _allowed(member.container)}
        return found

    def _any(self, members: Any) -> dict[str, Any] | None:
        nullable = any(member is None for member in members)
        found = [self._type(member) for member in members if member is not None]
        if not found or any(item is None for item in found):
            return None
        types = {item["type"] for item in found}
        if len(types) != 1:
            return None
        merged = {"type": types.pop()}
        if all("values" in item for item in found):
            merged["values"] = [value for item in found for value in item["values"]]
        if nullable:
            merged["nullable"] = True
        return merged

    def _list(self, items: list[Any]) -> dict[str, Any] | None:
        if len(items) != 1:
            return None
        element = self._type(items[0])
        if element is None:
            return None
        found = {"type": f"list[{element['type']}]"}
        if "values" in element:
            found["values"] = element["values"]
        return found

    def _dict(self, schema: dict[Any, Any]) -> dict[str, Any] | None:
        keys = {str(key) for key in schema}
        for name, required in STRUCTURES.items():
            if required <= keys:
                return {"type": name}
        return None


def _allowed(container: Any) -> list[Any]:
    """The values of a container in a stable order: a set's changes from one
    run of Python to the next, which would show as drift."""
    values = [_plain(value) for value in container]
    return sorted(values, key=str) if isinstance(container, (set, frozenset)) else values


def _plain(value: Any) -> Any:
    return value.value if isinstance(value, enum.Enum) else value


def _scalar(value: Any) -> str:
    if isinstance(value, bool):
        return "bool"
    if isinstance(value, int):
        return "int"
    if isinstance(value, float):
        return "float"
    return "string"


def dict_schemas(validator: Any, depth: int = 0) -> list[tuple[str, dict[Any, Any]]]:
    """Return the key schemas inside a discovery schema as (variant, keys)
    pairs. The variant is "" for keys every payload has; a tagged union (light:
    basic, json, template) yields one variant per alternative, named by the
    value its "schema" key requires."""
    if depth > 12:
        raise UnknownShape("a schema nested more than 12 deep")
    if isinstance(validator, dict):
        return [("", validator)]
    inner = getattr(validator, "schema", None)
    if inner is not None and inner is not validator:
        return dict_schemas(inner, depth + 1)
    kind = type(validator).__name__
    if kind == "TaggedUnion":
        cases = getattr(validator, "cases", None)
        if not cases:
            raise UnknownShape(f"a tagged union without named cases: {describe(validator)}")
        found = []
        for tag, member in cases.items():
            keys: dict[Any, Any] = {}
            for _, part in dict_schemas(member, depth + 1):
                keys.update(part)
            found.append((str(_plain(tag)), keys))
        return found
    if kind == "Any":
        raise UnknownShape(f"alternative schemas without tags: {describe(validator)}")
    if kind == "All":
        return [pair for member in validator.validators for pair in dict_schemas(member, depth + 1)]
    if qualified_name(validator) in CHECKS:
        return []
    raise UnknownShape(
        f"{describe(validator)} is part of a schema and may add options; "
        "if it adds none, list it in CHECKS"
    )
