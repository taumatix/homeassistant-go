"""Turn a Python type annotation into a spec type.

The rules are the same for every attribute of every domain:

  X | None                    X, nullable
  str, bool, int, float       themselves (Decimal is float, time is string)
  datetime, date              themselves
  a StrEnum of the domain     enum:<name>; any other StrEnum is a string
  an IntFlag                  flags
  an IntEnum                  int
  list, set, tuple, Sequence  list[element]
  dict, Mapping               map[value]
  Any, object, a bare dict    any
  a TypedDict or dataclass    struct:<name>, declared by the same rules
  int | float                 float
  date | datetime | str       string
  StrEnum | str               string
  any other union             any: Go has no sum types

Anything else raises, naming it. This module needs only the standard library.
"""

from __future__ import annotations

import collections.abc
import dataclasses
import datetime
import decimal
import enum
import types
import typing
from typing import Any, Callable


class Unresolved(Exception):
    """An annotation no rule types."""


SCALARS: dict[Any, str] = {
    str: "string",
    bool: "bool",
    int: "int",
    float: "float",
    decimal.Decimal: "float",
    datetime.time: "string",
    datetime.datetime: "datetime",
    datetime.date: "date",
    object: "any",
    Any: "any",
}

SEQUENCES = (
    list,
    set,
    frozenset,
    tuple,
    collections.deque,
    collections.abc.Sequence,
    collections.abc.Iterable,
)
MAPPINGS = (dict, collections.abc.Mapping, collections.abc.MutableMapping)


class Annotations:
    """Types annotations. enum_name returns the spec name of a StrEnum the
    domain declares, or None. struct is called with every TypedDict or
    dataclass met and returns its spec name."""

    def __init__(
        self,
        enum_name: Callable[[type], str | None],
        struct: Callable[[type], str],
    ):
        self._enum_name = enum_name
        self._struct = struct

    def type_of(self, annotation: Any) -> dict[str, Any]:
        """Return {"type": ..., "nullable"?: True}."""
        nullable = False
        members = _members(annotation)
        if type(None) in members:
            nullable = True
            members = [member for member in members if member is not type(None)]
        if not members:
            raise Unresolved(f"only None: {annotation!r}")
        found = {"type": self._union(members) if len(members) > 1 else self._single(members[0])}
        if nullable:
            found["nullable"] = True
        return found

    def _union(self, members: list[Any]) -> str:
        resolved = [self._single(member) for member in members]
        kinds = set(resolved)
        if len(kinds) == 1:
            return kinds.pop()
        if kinds <= {"int", "float"}:
            return "float"
        if "string" in kinds and all(k == "string" or k.startswith("enum:") for k in kinds):
            return "string"
        # A date, a date and time or the text of either: text on the wire.
        if kinds <= {"date", "datetime", "string"}:
            return "string"
        return "any"

    def _single(self, annotation: Any) -> str:
        if annotation in SCALARS:
            return SCALARS[annotation]
        if isinstance(annotation, type) and issubclass(annotation, enum.Enum):
            if issubclass(annotation, enum.IntFlag):
                return "flags"
            if issubclass(annotation, int):
                return "int"
            if issubclass(annotation, str):
                name = self._enum_name(annotation)
                return "string" if name is None else f"enum:{name}"
            raise Unresolved(f"an enum of neither str nor int: {annotation!r}")
        origin = typing.get_origin(annotation) or annotation
        arguments = typing.get_args(annotation)
        if origin is typing.Literal:
            return self._union([type(value) for value in arguments])
        if origin is typing.Annotated:
            return self._single(arguments[0])
        if typing.is_typeddict(annotation) or dataclasses.is_dataclass(annotation):
            return f"struct:{self._struct(annotation)}"
        if origin in SEQUENCES:
            elements = [a for a in arguments if a is not Ellipsis]
            if not elements:
                return "list[any]"
            distinct = {self.type_of(element)["type"] for element in elements}
            return f"list[{distinct.pop() if len(distinct) == 1 else 'any'}]"
        if origin in MAPPINGS:
            if not arguments:
                return "map[any]"
            return f"map[{self.type_of(arguments[1])['type']}]"
        if isinstance(annotation, typing.TypeVar):
            raise Unresolved(f"a type variable: {annotation!r}")
        # A type alias made with the "type" statement.
        if hasattr(annotation, "__value__"):
            return self.type_of(annotation.__value__)["type"]
        raise Unresolved(repr(annotation))


def _members(annotation: Any) -> list[Any]:
    if annotation is None:
        return [type(None)]
    if hasattr(annotation, "__value__") and not isinstance(annotation, type):
        return _members(annotation.__value__)
    if typing.get_origin(annotation) in (typing.Union, types.UnionType):
        return [m for part in typing.get_args(annotation) for m in _members(part)]
    return [annotation]
