"""Read what core's code declares, from its syntax tree.

Core says two things only in code: which property each state attribute is read
from, and which config option of an MQTT platform drives which method and
attribute. Both are written the same way in every domain, so one set of rules
reads them. Nothing is executed, and this module needs only the standard
library.

A resolver turns an expression naming a constant (CONF_STATE_TOPIC,
ClimateEntityStateAttribute.FAN_MODE) into its string, or None.
"""

from __future__ import annotations

import ast
from typing import Any, Callable, Iterator, NamedTuple

Resolve = Callable[[ast.expr], "str | None"]

# Reads which prepare a value instead of being it.
CONTEXT = {"hass", "supported_features", "precision", "entity_id"}

# Methods whose result is text whatever they are called on.
TEXT_METHODS = {"strftime", "isoformat"}


def _position(node: ast.AST) -> tuple[int, int]:
    return (node.lineno, node.col_offset)


def _is_self(node: ast.expr) -> bool:
    return isinstance(node, ast.Name) and node.id == "self"


def _aliases(function: ast.AST) -> dict[str, list[ast.expr]]:
    """Map each local variable to the expressions assigned to it."""
    found: dict[str, list[ast.expr]] = {}
    for node in ast.walk(function):
        if isinstance(node, ast.NamedExpr):
            found.setdefault(node.target.id, []).append(node.value)
        elif isinstance(node, ast.Assign):
            for target in node.targets:
                if isinstance(target, ast.Name):
                    found.setdefault(target.id, []).append(node.value)
        elif isinstance(node, ast.AnnAssign) and node.value is not None:
            if isinstance(node.target, ast.Name):
                found.setdefault(node.target.id, []).append(node.value)
    for values in found.values():
        values.sort(key=_position)
    return found


# The last element of a chain which reads one element of a collection.
ELEMENT = "[]"


def reads(expression: ast.expr, aliases: dict[str, list[ast.expr]]) -> list[list[str]]:
    """Return the chains read from self, in source order, following local
    variables: self.event.summary is ["event", "summary"]."""
    found: list[list[str]] = []

    def visit(node: ast.AST, suffix: list[str], seen: frozenset[str]) -> None:
        if isinstance(node, ast.Attribute):
            if _is_self(node.value):
                if node.attr not in CONTEXT:
                    chain = [node.attr, *suffix]
                    if chain not in found:
                        found.append(chain)
                return
            visit(node.value, [node.attr, *suffix], seen)
            return
        if isinstance(node, ast.Name):
            if node.id in aliases and node.id not in seen:
                for value in aliases[node.id]:
                    visit(value, suffix, seen | {node.id})
            return
        if isinstance(node, ast.NamedExpr):
            visit(node.value, suffix, seen)
            return
        if isinstance(node, ast.Subscript):
            visit(node.value, [ELEMENT, *suffix], seen)
            return
        if isinstance(node, (ast.List, ast.Tuple, ast.Set, ast.Dict)):
            # A literal collection: its members are not what it is read from.
            return
        if isinstance(node, ast.Call):
            # What a method returns is not what its object holds.
            if isinstance(node.func, ast.Attribute) and not _is_self(node.func.value):
                visit(node.func.value, [], seen)
            for argument in node.args:
                visit(argument, [], seen)
            return
        if isinstance(node, ast.IfExp):
            visit(node.body, suffix, seen)
            visit(node.orelse, suffix, seen)
            visit(node.test, [], seen)
            return
        for child in ast.iter_child_nodes(node):
            visit(child, suffix, seen)

    visit(expression, [], frozenset())
    return found


def is_text(expression: ast.expr, resolve: Resolve) -> bool:
    """Say whether the expression is text by construction: a formatted time, or
    a choice between two string constants (STATE_ON if x else STATE_OFF)."""
    if isinstance(expression, ast.Call) and isinstance(expression.func, ast.Attribute):
        return expression.func.attr in TEXT_METHODS
    if isinstance(expression, ast.IfExp):
        return all(
            isinstance(resolve(branch), str)
            for branch in (expression.body, expression.orelse)
        )
    return False


class Write(NamedTuple):
    """A place where a function writes a mapping key. wire is None where the
    key cannot be read; source then shows the code."""

    position: tuple[int, int]
    wire: str | None
    value: ast.expr
    source: str


def _is_inherited(expression: ast.expr, name: str) -> bool:
    """Say whether the expression is super().<name>, the mapping the base class
    builds, which is read from that class."""
    return (
        isinstance(expression, ast.Attribute)
        and expression.attr == name
        and isinstance(expression.value, ast.Call)
        and getattr(expression.value.func, "id", None) == "super"
    )


def _writes(function: ast.AST, resolve: Resolve) -> Iterator[Write]:
    """Yield every write of a key into a mapping the function may build."""
    name = getattr(function, "name", "")

    def unread(node: ast.AST, source: str) -> Write:
        return Write(_position(node), None, ast.Constant(None), source)

    def merged(node: ast.AST, mapping: ast.expr, source: str) -> Iterator[Write]:
        # A literal's keys are read where the literal is.
        if not (isinstance(mapping, ast.Dict) or _is_inherited(mapping, name)):
            yield unread(node, source)

    def keyed(key: ast.expr, value: ast.expr, source: str) -> Write:
        return Write(_position(key), resolve(key), value, source)

    def arguments(call: ast.Call) -> Iterator[Write]:
        source = ast.unparse(call)
        for argument in call.args:
            yield from merged(argument, argument, source)
        for keyword in call.keywords:
            if keyword.arg is None:
                yield unread(keyword.value, source)
            else:
                yield Write(_position(keyword.value), keyword.arg, keyword.value, source)

    for node in ast.walk(function):
        if isinstance(node, ast.Dict):
            for key, value in zip(node.keys, node.values):
                if key is None:
                    yield from merged(value, value, f"{{**{ast.unparse(value)}}}")
                else:
                    yield keyed(key, value, f"{{{ast.unparse(key)}: {ast.unparse(value)}}}")
        elif isinstance(node, ast.DictComp):
            yield unread(node, ast.unparse(node))
        elif isinstance(node, (ast.Assign, ast.AnnAssign, ast.AugAssign)) and node.value is not None:
            targets = node.targets if isinstance(node, ast.Assign) else [node.target]
            for target in targets:
                if isinstance(target, ast.Subscript):
                    written = keyed(target.slice, node.value, ast.unparse(node))
                    yield written._replace(position=_position(target))
                elif isinstance(node, ast.AugAssign) and isinstance(node.op, ast.BitOr):
                    yield from merged(node, node.value, ast.unparse(node))
        elif isinstance(node, ast.Call):
            method = node.func.attr if isinstance(node.func, ast.Attribute) else None
            if method == "update" or getattr(node.func, "id", None) == "dict":
                yield from arguments(node)
            elif method == "setdefault" and node.args:
                value = node.args[1] if len(node.args) > 1 else ast.Constant(None)
                yield keyed(node.args[0], value, ast.unparse(node))


def unread_writes(function: ast.AST, resolve: Resolve) -> list[str]:
    """Return the code of every write whose keys assigned_attributes cannot
    read, in source order: an attribute may be hiding there."""
    writes = sorted(_writes(function, resolve), key=lambda write: write.position)
    return [write.source for write in writes if write.wire is None]


class Exceptions:
    """What may go unread, with the reason for each. unused names the entries
    nothing matched, which are out of date."""

    def __init__(self, reasons: dict[str, str]):
        self._reasons = reasons
        self._used: set[str] = set()

    def covers(self, name: str) -> bool:
        if name not in self._reasons:
            return False
        self._used.add(name)
        return True

    def unused(self) -> list[str]:
        return sorted(set(self._reasons) - self._used)


def assigned_attributes(function: ast.AST, resolve: Resolve) -> list[dict[str, Any]]:
    """Return every attribute a state_attributes or capability_attributes
    method sets: {"wire": str, "reads": [[str]], "text": bool}, in source
    order."""
    aliases = _aliases(function)
    found = []
    for write in sorted(_writes(function, resolve), key=lambda write: write.position):
        wire, value = write.wire, write.value
        if wire is None:
            continue
        entry = {"wire": wire, "reads": reads(value, aliases), "text": is_text(value, resolve)}
        if isinstance(value, ast.Attribute) and isinstance(value.value, ast.Name):
            # A constant such as an enum member: its owner may be its type.
            entry["constant"] = value.value.id
        found.append(entry)
    return found


def self_reads(function: ast.AST) -> list[str]:
    """Return the names read from self, in source order."""
    nodes = [
        node
        for node in ast.walk(function)
        if isinstance(node, ast.Attribute) and _is_self(node.value)
    ]
    return list(dict.fromkeys(node.attr for node in sorted(nodes, key=_position)))


def returned(function: ast.AST) -> list[ast.expr]:
    """Return the expressions the function returns, in source order."""
    nodes = [
        node
        for node in ast.walk(function)
        if isinstance(node, ast.Return) and node.value is not None
    ]
    return [node.value for node in sorted(nodes, key=_position)]


# ---- MQTT platforms ----


def _functions(body: list[ast.stmt]) -> dict[str, ast.FunctionDef | ast.AsyncFunctionDef]:
    return {
        node.name: node
        for node in body
        if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef))
    }


def _attribute_name(name: str) -> str:
    return name.removeprefix("_attr_")


def _config_key(node: ast.expr, resolve: Resolve) -> str | None:
    """Return the option read by config[KEY] or config.get(KEY)."""
    key = None
    if isinstance(node, ast.Subscript):
        holder, key = node.value, node.slice
    elif (
        isinstance(node, ast.Call)
        and isinstance(node.func, ast.Attribute)
        and node.func.attr == "get"
        and len(node.args) == 1
    ):
        holder, key = node.func.value, node.args[0]
    else:
        return None
    name = holder.attr if isinstance(holder, ast.Attribute) else getattr(holder, "id", "")
    return resolve(key) if name.lstrip("_") == "config" else None


def subscriptions(cls: ast.ClassDef, resolve: Resolve) -> dict[str, list[str]]:
    """Map each topic option the platform subscribes to onto the entity
    attributes its messages update, as add_subscription declares them."""
    found: dict[str, set[str]] = {}
    for function in _functions(cls.body).values():
        aliases = _aliases(function)
        for node in ast.walk(function):
            if not (
                isinstance(node, ast.Call)
                and getattr(node.func, "attr", None) == "add_subscription"
                and node.args
            ):
                continue
            topic = resolve(node.args[0])
            if topic is None:
                raise ValueError(
                    f"{cls.name}: add_subscription of {ast.unparse(node.args[0])}, "
                    "which is not a constant"
                )
            tracked = node.args[2] if len(node.args) > 2 else None
            if isinstance(tracked, ast.Name) and tracked.id in aliases:
                tracked = aliases[tracked.id][-1]
            attributes = found.setdefault(topic, set())
            if isinstance(tracked, ast.Set):
                for element in tracked.elts:
                    if isinstance(element, ast.Constant):
                        attributes.add(_attribute_name(element.value))
    return {topic: sorted(attributes) for topic, attributes in found.items()}


def commands(cls: ast.ClassDef, resolve: Resolve) -> dict[str, list[str]]:
    """Map each async_<method> onto the options it uses, following the private
    helpers it calls but no other service method."""
    functions = _functions(cls.body)

    def used(name: str, seen: set[str]) -> list[str]:
        if name in seen:
            return []
        seen.add(name)
        keys: list[str] = []
        nodes = sorted(
            (n for n in ast.walk(functions[name]) if isinstance(n, (ast.Name, ast.Attribute))),
            key=_position,
        )
        for node in nodes:
            if isinstance(node, ast.Name) and node.id.startswith("CONF_"):
                key = resolve(node)
                if key is not None:
                    keys.append(key)
            elif (
                isinstance(node, ast.Attribute)
                and _is_self(node.value)
                and node.attr in functions
                and node.attr.startswith("_")
            ):
                keys.extend(used(node.attr, seen))
        return keys

    found = {}
    for name, function in functions.items():
        if not name.startswith("async_") or not isinstance(function, ast.AsyncFunctionDef):
            continue
        keys = list(dict.fromkeys(used(name, set())))
        if keys:
            found[name.removeprefix("async_")] = keys
    return found


def seeds(cls: ast.ClassDef, resolve: Resolve) -> dict[str, str]:
    """Map each option the platform copies into an entity attribute unchanged:
    self._attr_x = config[KEY]."""
    found: dict[str, str] = {}
    for function in _functions(cls.body).values():
        for node in ast.walk(function):
            if isinstance(node, ast.Assign) and len(node.targets) == 1:
                target, value = node.targets[0], node.value
            elif isinstance(node, ast.AnnAssign) and node.value is not None:
                target, value = node.target, node.value
            else:
                continue
            if not (
                isinstance(target, ast.Attribute)
                and _is_self(target.value)
                and target.attr.startswith("_attr_")
            ):
                continue
            key = _config_key(value, resolve)
            if key is not None:
                found[key] = _attribute_name(target.attr)
    return found


def fallbacks(cls: ast.ClassDef, resolve: Resolve) -> dict[str, str]:
    """Map each option onto the one the platform reads where it is unset or
    empty: config.get(A) or config[B], A possibly held in a local name."""
    found: dict[str, str] = {}
    for function in _functions(cls.body).values():
        aliases = _aliases(function)
        for node in ast.walk(function):
            if not (isinstance(node, ast.BoolOp) and isinstance(node.op, ast.Or)):
                continue
            for first, second in zip(node.values, node.values[1:]):
                if isinstance(first, ast.Name) and first.id in aliases:
                    first = aliases[first.id][-1]
                option, other = _config_key(first, resolve), _config_key(second, resolve)
                if option is not None and other is not None:
                    _add_fallback(found, option, other, cls.name)
    return found


def _add_fallback(found: dict[str, str], option: str, other: str, where: str) -> None:
    if found.setdefault(option, other) != other:
        raise ValueError(f"{where}: {option} falls back to both {found[option]} and {other}")


def platform_wiring(tree: ast.Module, resolve: Resolve) -> dict[str, Any]:
    """Merge the wiring of every class of a platform module."""
    subscribed: dict[str, set[str]] = {}
    used: dict[str, list[str]] = {}
    copied: dict[str, str] = {}
    stand_ins: dict[str, str] = {}
    for cls in (node for node in tree.body if isinstance(node, ast.ClassDef)):
        for option, other in fallbacks(cls, resolve).items():
            _add_fallback(stand_ins, option, other, cls.name)
        for topic, attributes in subscriptions(cls, resolve).items():
            subscribed.setdefault(topic, set()).update(attributes)
        for method, keys in commands(cls, resolve).items():
            used[method] = list(dict.fromkeys(used.get(method, []) + keys))
        copied.update(seeds(cls, resolve))
    return {
        "subscriptions": {t: sorted(a) for t, a in subscribed.items()},
        "commands": used,
        "seeds": copied,
        "fallbacks": stand_ins,
    }
