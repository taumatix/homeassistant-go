"""Read one entity domain out of Home Assistant core: what its entity class
publishes, and what its MQTT platform accepts. No code here is specific to a
domain: whatever differs between them is read from core.

Every problem is appended to Domain.problems, naming what could not be read;
the caller fails on any.
"""

from __future__ import annotations

import ast
import dataclasses
import enum
import importlib
import inspect
import json
import pathlib
import pkgutil
import sys
import typing
from typing import Any

import homeassistant.components
from homeassistant.helpers.entity import Entity, ToggleEntity

import annotations
import shapes
import sources

COMPONENTS = pathlib.Path(homeassistant.components.__path__[0])

# Enums which name keys and methods, not values.
NOT_VOCABULARIES = ("Attribute", "Service", "Services", "ServiceArgument")

# Attributes every entity may publish, when its component declares them.
COMMON_ATTRIBUTES = ("device_class", "supported_features", "unit_of_measurement")

_PROP_LOOP = "a loop over PROP_TO_ATTR, whose values are members of the component's attribute enum, all read"

# The writes in attribute methods whose keys the syntax does not show.
UNREAD_WRITES = sources.Exceptions(
    {
        "air_quality AirQualityEntity.state_attributes: data[attr] = value": _PROP_LOOP,
        "lock LockEntity.state_attributes: state_attr[attr] = value": _PROP_LOOP,
        "media_player MediaPlayerEntity.state_attributes: state_attr[attr] = value": _PROP_LOOP,
        "light LightEntity.state_attributes: data.update(self._light_internal_convert_color(color_mode))": (
            "colour conversions, keyed by members of LightEntityStateAttribute, all read"
        ),
        "event EventEntity.state_attributes: attributes |= last_event_attributes": (
            "what an integration attaches to one event, under names of its own"
        ),
    }
)

# The MQTT platforms which are not entity platforms, and their schema.
EXTRA_PLATFORMS = {"tag": "DISCOVERY_SCHEMA", "device_trigger": "TRIGGER_DISCOVERY_SCHEMA"}


def load(name: str) -> Any:
    """Import a module, or return None when core has no module of that name."""
    try:
        return importlib.import_module(name)
    except ModuleNotFoundError as error:
        if error.name and (name == error.name or name.startswith(error.name + ".")):
            return None
        raise


def strings(domain: str) -> dict[str, Any]:
    """Core's resolved English strings of a component (Apache-2.0)."""
    path = COMPONENTS / domain / "translations" / "en.json"
    return json.loads(path.read_text(encoding="utf-8")) if path.exists() else {}


def plain(value: Any) -> Any:
    """Return value as JSON holds it."""
    if isinstance(value, enum.Enum):
        return plain(value.value)
    if isinstance(value, (list, tuple, set, frozenset)):
        items = [plain(item) for item in value]
        return sorted(items, key=str) if isinstance(value, (set, frozenset)) else items
    if isinstance(value, dict):
        return {str(plain(k)): plain(v) for k, v in value.items()}
    if value is None or isinstance(value, (str, int, float, bool)):
        return value
    return str(value)


def syntax(function: Any) -> ast.AST:
    """Parse the source of a function, however it is wrapped."""
    source = inspect.getsource(inspect.unwrap(function))
    if source[0].isspace():
        # A method keeps its indentation, which only a block may have.
        return ast.parse("if True:\n" + source).body[0].body[0]
    return ast.parse(source).body[0]


def underlying(descriptor: Any) -> Any:
    """Return the function behind a property of any flavour, or None."""
    for name in ("fget", "func", "wrapped", "__wrapped__"):
        function = getattr(descriptor, name, None)
        if inspect.isfunction(function):
            return function
    return descriptor if inspect.isfunction(descriptor) else None


def hints(target: Any) -> dict[str, Any]:
    """Return the evaluated annotations of a function or class."""
    return inspect.get_annotations(target, eval_str=True)


class Domain:
    def __init__(self, kind: str, problems: list[str]):
        self.kind = kind
        self.problems = problems
        self.package = f"homeassistant.components.{kind}"
        self.component = load(self.package)
        self.structs: dict[str, dict[str, Any]] = {}
        self.enums = self._enums()
        self.annotations = annotations.Annotations(self._enum_name, self._struct)

    # ---- declarations ----

    def _own(self, thing: Any) -> bool:
        module = getattr(thing, "__module__", "")
        return module == self.package or module.startswith(self.package + ".")

    def _modules(self) -> list[Any]:
        modules = [self.component, load(self.package + ".const")]
        return [module for module in modules if module is not None]

    def _enums(self) -> dict[str, type]:
        found = {}
        for module in self._modules():
            for name, thing in vars(module).items():
                if (
                    isinstance(thing, type)
                    and issubclass(thing, enum.Enum)
                    and self._own(thing)
                    and name == thing.__name__
                    and not name.endswith(NOT_VOCABULARIES)
                    and issubclass(thing, (str, enum.IntFlag))
                ):
                    found[name] = thing
        return found

    def _enum_name(self, cls: type) -> str | None:
        if cls.__name__ in self.enums:
            return cls.__name__
        if self._own(cls):
            self.enums[cls.__name__] = cls
            return cls.__name__
        return None

    def _struct(self, cls: type) -> str:
        name = cls.__name__
        if name in self.structs:
            return name
        self.structs[name] = {"name": name, "fields": []}
        try:
            declared: dict[str, Any] = {}
            for base in reversed(cls.__mro__):
                declared.update(hints(base))
        except (NameError, AttributeError, TypeError) as error:
            self.problems.append(f"{self.kind}: the fields of {name}: {error}")
            return name
        if dataclasses.is_dataclass(cls):
            names = [field.name for field in dataclasses.fields(cls)]
        else:
            names = list(declared)
        for field in _wire_fields(names, declared):
            # native_x is what an integration provides; the wire says x.
            entry: dict[str, Any] = {"name": field.removeprefix("native_")}
            try:
                annotation = declared[field]
                # Required and NotRequired say whether the key may be left out.
                if typing.get_origin(annotation) in (typing.Required, typing.NotRequired):
                    annotation = typing.get_args(annotation)[0]
                entry.update(self.annotations.type_of(annotation))
            except annotations.Unresolved as error:
                # An object only Python can hold: the structure never travels.
                self.structs[name]["notOnTheWire"] = f"{field}: {error}"
            self.structs[name]["fields"].append(entry)
        return name

    def entity_classes(self) -> list[type]:
        return sorted(
            (
                thing
                for thing in vars(self.component).values()
                if isinstance(thing, type) and issubclass(thing, Entity) and self._own(thing)
            ),
            key=lambda cls: (len(cls.__mro__), cls.__name__),
        )

    def resolver(self, module: Any) -> sources.Resolve:
        """Resolve a constant name or enum member in module's namespace."""

        def resolve(node: ast.expr) -> str | None:
            if isinstance(node, ast.Name):
                value = getattr(module, node.id, None)
            elif isinstance(node, ast.Attribute) and isinstance(node.value, ast.Name):
                owner = getattr(module, node.value.id, None)
                value = getattr(owner, node.attr, None) if isinstance(owner, type) else None
            elif isinstance(node, ast.Constant):
                value = node.value
            else:
                return None
            return str(plain(value)) if isinstance(value, str) else None

        return resolve

    # ---- the entity ----

    def _annotation_of(self, classes: list[type], name: str) -> dict[str, Any] | None:
        """Type the property or attribute called name of the entity classes."""
        errors = []
        for cls in classes:
            for base in cls.__mro__:
                if base in (Entity, ToggleEntity, object):
                    continue
                candidates = [name, f"_attr_{name}"]
                if name.startswith("__"):
                    candidates = [f"_{base.__name__.lstrip('_')}{name}"]
                function = underlying(base.__dict__.get(name))
                try:
                    if function is not None and "return" in hints(function):
                        return self.annotations.type_of(hints(function)["return"])
                    declared = hints(base)
                    for candidate in candidates:
                        if candidate in declared:
                            return self.annotations.type_of(declared[candidate])
                except (annotations.Unresolved, NameError, AttributeError, TypeError) as error:
                    errors.append(str(error))
        if errors:
            raise annotations.Unresolved("; ".join(dict.fromkeys(errors)))
        return None

    def _type_chain(self, classes: list[type], chain: list[str]) -> dict[str, Any] | None:
        found = self._annotation_of(classes, chain[0])
        for field in chain[1:]:
            if found is not None and field == sources.ELEMENT:
                if not found["type"].startswith("list["):
                    return None
                found = {"type": found["type"].removeprefix("list[").removesuffix("]")}
                continue
            if found is None or not found["type"].startswith("struct:"):
                return None
            struct = self.structs[found["type"].removeprefix("struct:")]
            found = next(
                (
                    {k: v for k, v in f.items() if k != "name"}
                    for f in struct["fields"]
                    if f["name"] == field and "type" in f
                ),
                None,
            ) or self._computed_field(struct["name"], field)
        return found

    def _computed_field(self, struct: str, name: str) -> dict[str, Any] | None:
        """Type a property of a dataclass the entity reads through."""
        for module in self._modules():
            cls = getattr(module, struct, None)
            function = underlying(inspect.getattr_static(cls, name, None)) if cls else None
            if function is not None and "return" in hints(function):
                return self.annotations.type_of(hints(function)["return"])
        return None

    def _tables(self) -> dict[str, str]:
        """Map wire names onto properties through the module level tables some
        components loop over (PROP_TO_ATTR)."""
        found: dict[str, str] = {}
        for module in self._modules():
            for table in vars(module).values():
                if isinstance(table, dict) and table:
                    for key, value in table.items():
                        if type(value).__name__.endswith("Attribute") and isinstance(value, str):
                            if isinstance(key, str):
                                found.setdefault(str(plain(value)), str(key))
        return found

    def _assigned(self, classes: list[type]) -> dict[str, list[dict[str, Any]]]:
        """Collect what the classes' attribute methods set, keyed by wire name."""
        found: dict[str, list[dict[str, Any]]] = {}
        for cls in classes:
            resolve = self.resolver(sys.modules[cls.__module__])
            for name in ("state_attributes", "capability_attributes"):
                function = underlying(cls.__dict__.get(name))
                if function is None:
                    continue
                tree = syntax(function)
                for entry in sources.assigned_attributes(tree, resolve):
                    found.setdefault(entry["wire"], []).append(entry)
                for source in sources.unread_writes(tree, resolve):
                    where = f"{self.kind} {cls.__name__}.{name}: {source}"
                    if not UNREAD_WRITES.covers(where):
                        self.problems.append(f"{where}: its keys cannot be read; if no attribute is lost, list it in UNREAD_WRITES")
        return found

    def _wire_members(self) -> dict[str, str]:
        """Map each wire name the component's attribute enums declare onto the
        member naming it."""
        found: dict[str, str] = {}
        for module in self._modules():
            for name, thing in vars(module).items():
                if (
                    isinstance(thing, type)
                    and issubclass(thing, enum.StrEnum)
                    and self._own(thing)
                    and name.endswith(("StateAttribute", "CapabilityAttribute"))
                ):
                    for member in thing:
                        found.setdefault(member.value, member.name.lower())
        return found

    def attributes(self, classes: list[type], translated: dict[str, Any]) -> list[dict[str, Any]]:
        members = self._wire_members()
        assigned = self._assigned(classes)
        tables = self._tables()
        entries = []
        for wire in sorted(set(members) | set(assigned)):
            entry = self._attribute(classes, wire, members.get(wire), assigned.get(wire, []), tables)
            entries.append(entry)
        known = {entry["name"] for entry in entries}
        for name in COMMON_ATTRIBUTES:
            entry = self._common(classes, name)
            if entry is not None and name not in known:
                entries.append(entry)
        for entry in entries:
            texts = translated.get(entry["name"], {})
            if "name" in texts:
                entry["description"] = texts["name"]
            if "state" in texts and entry.get("type") in ("string", "list[string]"):
                entry["values"] = sorted(texts["state"])
            elif "state" in texts and entry.get("type", "").startswith(("enum:", "list[enum:")):
                entry["values"] = sorted(texts["state"])
        return sorted(entries, key=lambda entry: entry["name"])

    def _attribute(
        self,
        classes: list[type],
        wire: str,
        member: str | None,
        assigned: list[dict[str, Any]],
        tables: dict[str, str],
    ) -> dict[str, Any]:
        chains = [[tables[wire]]] if wire in tables else []
        # A property named like the wire key is the attribute. Otherwise what
        # the code reads says which property it is, then the member naming it.
        chains += [[f"native_{wire}"], [wire]]
        chains += [chain for use in assigned for chain in use["reads"]]
        if member:
            chains += [[f"native_{member}"], [member]]
        errors = []
        for chain in chains:
            try:
                found = self._type_chain(classes, chain)
            except annotations.Unresolved as error:
                errors.append(f"{'.'.join(chain)}: {error}")
                continue
            if found is None:
                continue
            if chain[-1] == sources.ELEMENT:
                chain = chain[:-1]
            public = len(chain) == 1 and not chain[0].startswith("_")
            entry = {"name": wire, "property": chain[0] if public else wire, **found}
            if any(use["text"] for use in assigned):
                entry["type"] = "string"
            return entry
        if any(use["text"] for use in assigned):
            return {"name": wire, "property": wire, "type": "string"}
        owners = {use.get("constant") for use in assigned}
        if len(owners) == 1 and owners <= set(self.enums):
            return {"name": wire, "property": wire, "type": f"enum:{owners.pop()}"}
        return {
            "name": wire,
            "property": wire,
            "unresolved": "; ".join(dict.fromkeys(errors)) or "no annotated property found",
        }

    def _common(self, classes: list[type], name: str) -> dict[str, Any] | None:
        if name == "supported_features":
            if any(issubclass(e, enum.IntFlag) for e in self.enums.values()):
                return {"name": name, "property": name, "type": "flags"}
            return None
        if name == "device_class":
            classes_enum = sorted(n for n in self.enums if n.endswith("DeviceClass"))
            if len(classes_enum) == 1:
                return {"name": name, "property": name, "type": f"enum:{classes_enum[0]}", "nullable": True}
            return None
        for cls in classes:
            for base in cls.__mro__:
                if self._own(base) and {name, f"native_{name}"} & set(base.__dict__):
                    return {"name": name, "property": name, "type": "string", "nullable": True}
        return None

    def state(self, classes: list[type]) -> dict[str, Any]:
        """Describe the entity state from the classes' state properties."""
        reads: list[str] = []
        constants: set[str] = set()
        enums: set[str] = set()
        direct: list[str] = []
        for cls in classes:
            function = underlying(cls.__dict__.get("state"))
            if function is None:
                if issubclass(cls, ToggleEntity):
                    reads.append("is_on")
                    constants |= {"STATE_ON", "STATE_OFF"}
                continue
            tree = syntax(function)
            reads += sources.self_reads(tree)
            for node in ast.walk(tree):
                if isinstance(node, ast.Name) and node.id.startswith("STATE_"):
                    constants.add(node.id)
            for expression in sources.returned(tree):
                if isinstance(expression, ast.Attribute) and isinstance(expression.value, ast.Name):
                    if expression.value.id == "self":
                        direct.append(expression.attr)
                    elif expression.value.id in self.enums:
                        enums.add(expression.value.id)
        state: dict[str, Any] = {"reads": list(dict.fromkeys(reads))}
        if {"STATE_ON", "STATE_OFF"} <= constants:
            state["onOff"] = True
        public = [name for name in dict.fromkeys(direct) if not name.startswith("__")]
        if len(public) == 1:
            state["property"] = public[0].removeprefix("_attr_")
        # Only what the state is: the property it returns, or the one thing it
        # reads.
        only = state["reads"] if len(state["reads"]) == 1 else []
        for name in public or only:
            try:
                found = self._annotation_of(classes, name)
            except annotations.Unresolved:
                continue
            if found and found["type"].startswith("enum:"):
                enums.add(found["type"].removeprefix("enum:"))
                state.setdefault("property", name)
                break
        if len(enums) == 1:
            state["enum"] = enums.pop()
        if "property" in state:
            try:
                found = self._annotation_of(classes, state["property"])
            except annotations.Unresolved:
                found = None
            if found:
                state["type"] = found["type"]
        return state

    def structures_of_interface(self, classes: list[type]) -> None:
        """Declare the TypedDicts and dataclasses of the component which the
        entity's public methods return: callers meet them as service
        responses."""
        for cls in classes:
            for name, member in cls.__dict__.items():
                function = underlying(member)
                if function is None or name.startswith("_"):
                    continue
                try:
                    annotation = hints(function).get("return")
                except (NameError, AttributeError, TypeError) as error:
                    self.problems.append(
                        f"{self.kind}: the annotations of {cls.__name__}.{name}: {error}"
                    )
                    continue
                for part in _leaves(annotation):
                    if isinstance(part, type) and self._own(part):
                        # What an entity stores to restore itself stays inside.
                        if part.__name__.endswith("ExtraStoredData"):
                            continue
                        if typing.is_typeddict(part) or dataclasses.is_dataclass(part):
                            self._struct(part)

    def entity(self) -> dict[str, Any] | None:
        classes = self.entity_classes() if self.component else []
        if not classes:
            return None
        translated = strings(self.kind).get("entity_component", {}).get("_", {})
        entity: dict[str, Any] = {
            "attributes": self.attributes(classes, translated.get("state_attributes", {})),
            "state": self.state(classes),
        }
        if "state" in translated:
            entity["state"]["values"] = sorted(translated["state"])
        self.structures_of_interface(classes)
        if self.structs:
            entity["structs"] = [self.structs[name] for name in sorted(self.structs)]
        entity["enums"] = [self._enum_spec(self.enums[name]) for name in sorted(self.enums)]
        return entity

    def _enum_spec(self, cls: type) -> dict[str, Any]:
        flags = issubclass(cls, enum.IntFlag)
        found: dict[str, Any] = {"name": cls.__name__, "members": []}
        if flags:
            found["flags"] = True
        for name, member in cls.__members__.items():
            found["members"].append({"name": name, "value": plain(member.value)})
        if flags:
            found["members"].sort(key=lambda m: m["value"])
        return found

    # ---- MQTT ----

    def mqtt(self, texts: dict[str, str], shaper: shapes.Shapes) -> dict[str, Any] | None:
        module = load(f"homeassistant.components.mqtt.{self.kind}")
        if self.kind == "device_trigger" and module is None:
            return None
        if module is None:
            return None
        attribute = EXTRA_PLATFORMS.get(self.kind, "DISCOVERY_SCHEMA")
        schema = getattr(module, attribute, None)
        if schema is None:
            # Some mqtt modules serve an entity platform which has no discovery.
            self.problems.append(f"{self.kind}: {module.__name__} declares no {attribute}")
            return None
        fields: dict[str, dict[str, Any]] = {}
        variants: dict[str, set[str]] = {}
        names: list[str] = []
        try:
            for variant, keys in shapes.dict_schemas(schema):
                if variant and variant not in names:
                    names.append(variant)
                for key, validator in keys.items():
                    self._field(fields, variants, shaper, variant, key, validator)
        except shapes.UnknownShape as error:
            self.problems.append(f"{self.kind}: {error}")
            return None
        for name, field in fields.items():
            seen = variants[name] - {""}
            if "" not in variants[name] and seen != set(names):
                field["variants"] = sorted(seen)
                field.pop("required", None)
            if name in texts:
                field["description"] = texts[name]
        platform: dict[str, Any] = {"fields": [fields[name] for name in sorted(fields)]}
        if names:
            platform["variants"] = sorted(names)
        platform["wiring"] = self._wiring(module)
        return platform

    def _field(
        self,
        fields: dict[str, dict[str, Any]],
        variants: dict[str, set[str]],
        shaper: shapes.Shapes,
        variant: str,
        key: Any,
        validator: Any,
    ) -> None:
        name = str(key)
        try:
            entry = {"name": name, **shaper.type_of(validator)}
        except shapes.UnknownShape as error:
            self.problems.append(f"{self.kind}: option {name} has a validator with no type: {error}")
            return
        marker = type(key).__name__
        if marker == "Required":
            entry["required"] = True
        group = getattr(key, "group_of_exclusion", None) or getattr(key, "group_of_inclusion", None)
        if group:
            entry["group"] = str(group)
        default = getattr(key, "default", None)
        if callable(default):
            entry["default"] = plain(default())
        previous = fields.get(name)
        variants.setdefault(name, set()).add(variant)
        if previous is None:
            fields[name] = entry
            return
        if previous["type"] != entry["type"]:
            self.problems.append(
                f"{self.kind}: option {name} is both {previous['type']} and {entry['type']}"
            )
            return
        if "values" in entry:
            merged = previous.get("values", []) + entry["values"]
            previous["values"] = list(dict.fromkeys(merged))
        if variant == "":
            # The later of two schemas of one payload overrides the earlier.
            previous.update({k: v for k, v in entry.items() if k != "values"})
        elif previous.get("default") != entry.get("default"):
            previous.pop("default", None)

    def _wiring(self, module: Any) -> dict[str, Any]:
        modules = [module]
        if hasattr(module, "__path__"):
            modules += [
                importlib.import_module(f"{module.__name__}.{sub.name}")
                for sub in pkgutil.iter_modules(module.__path__)
            ]
        merged: dict[str, Any] = {"subscriptions": {}, "commands": {}, "seeds": {}, "fallbacks": {}}
        for part in modules:
            tree = ast.parse(inspect.getsource(part))
            try:
                wiring = sources.platform_wiring(tree, self.resolver(part))
            except ValueError as error:
                self.problems.append(f"{self.kind}: {part.__name__}: {error}")
                continue
            for topic, updated in wiring["subscriptions"].items():
                known = merged["subscriptions"].get(topic, [])
                merged["subscriptions"][topic] = sorted({*known, *updated})
            for method, keys in wiring["commands"].items():
                known = merged["commands"].get(method, [])
                merged["commands"][method] = list(dict.fromkeys(known + keys))
            merged["seeds"].update(wiring["seeds"])
            for option, other in wiring["fallbacks"].items():
                if merged["fallbacks"].setdefault(option, other) != other:
                    self.problems.append(f"{self.kind}: {option} has two fallbacks across its modules")
        return merged


def _wire_fields(names: list[str], declared: dict[str, Any]) -> list[str]:
    """Drop the x declared as None beside a native_x: it only forbids setting
    it."""
    return [
        name
        for name in names
        if not (f"native_{name}" in names and declared.get(name) in (None, type(None)))
        and not (name.startswith("native_") and declared.get(name.removeprefix("native_")) not in (None, type(None)))
    ]


def _leaves(annotation: Any) -> list[Any]:
    arguments = typing.get_args(annotation)
    if not arguments:
        return [annotation]
    return [leaf for argument in arguments for leaf in _leaves(argument)]
