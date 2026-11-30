"""The extractor's rules, and above all its refusals.

These need only the standard library (`make extract-test`): the modules under
test read validators, annotations and syntax trees by their shape, so fakes of
those shapes stand in for Home Assistant. What only Home Assistant can show is
checked from the committed spec by the Go tests and by the nightly re-extraction.
"""

from __future__ import annotations

import ast
import dataclasses
import datetime
import enum
import textwrap
import typing
import unittest

import annotations
import shapes
import sources


def validator(kind: str, **attributes):
    """An object shaped like a validator class of that name."""
    return type(kind, (), {})() if not attributes else _with(type(kind, (), {})(), attributes)


def _with(target, attributes):
    for name, value in attributes.items():
        setattr(target, name, value)
    return target


def string(value):
    return value


string.__module__ = "homeassistant.helpers.config_validation"


def core_function(component: str, name: str):
    """A function declared in a component of core."""

    def function(value):
        return value

    function.__module__ = f"homeassistant.components.{component}"
    function.__qualname__ = name
    return function


class Colour(enum.StrEnum):
    RED = "red"
    BLUE = "blue"


class ShapesTest(unittest.TestCase):
    def type_of(self, shape):
        return shapes.Shapes().type_of(shape)

    def test_an_unknown_validator_fails_by_name(self):
        def brand_new_validator(value):
            return value

        with self.assertRaisesRegex(shapes.UnknownShape, "brand_new_validator"):
            self.type_of(brand_new_validator)

    def test_an_unknown_validator_object_fails_by_class(self):
        with self.assertRaisesRegex(shapes.UnknownShape, "Brandnew"):
            self.type_of(validator("Brandnew"))

    def test_all_takes_the_first_member_with_a_type(self):
        refined = validator("All", validators=[string, validator("Range")])

        self.assertEqual({"type": "string"}, self.type_of(refined))

    def test_all_of_refinements_only_fails(self):
        with self.assertRaises(shapes.UnknownShape):
            self.type_of(validator("All", validators=[validator("Range")]))

    def test_any_with_none_is_nullable(self):
        self.assertEqual(
            {"type": "string", "nullable": True},
            self.type_of(validator("Any", validators=[string, None])),
        )

    def test_any_of_different_types_fails(self):
        with self.assertRaises(shapes.UnknownShape):
            self.type_of(validator("Any", validators=[string, int]))

    def test_any_with_an_unknown_alternative_fails(self):
        with self.assertRaises(shapes.UnknownShape):
            self.type_of(validator("Any", validators=[string, validator("Brandnew")]))

    def test_coercing_to_an_enum_names_the_values(self):
        self.assertEqual(
            {"type": "string", "values": ["red", "blue"]},
            self.type_of(validator("Coerce", type=Colour)),
        )

    def test_values_from_a_set_come_out_in_a_stable_order(self):
        allowed = validator("In", container=frozenset({"c", "a", "b"}))

        self.assertEqual(["a", "b", "c"], self.type_of(allowed)["values"])

    def test_values_from_a_list_keep_cores_order(self):
        allowed = validator("In", container=["c", "a"])

        self.assertEqual(["c", "a"], self.type_of(allowed)["values"])

    def test_a_list_takes_the_element_named_after_it(self):
        listed = validator("All", validators=[validator("EnsureList"), [int]])

        self.assertEqual({"type": "list[int]"}, self.type_of(listed))

    def test_an_unknown_mapping_fails(self):
        with self.assertRaises(shapes.UnknownShape):
            self.type_of({"surprise": string})

    def test_a_tagged_union_yields_a_variant_per_case(self):
        union = validator("TaggedUnion", cases={"basic": {"a": string}, "json": {"b": string}})

        self.assertEqual(["basic", "json"], [name for name, _ in shapes.dict_schemas(union)])

    def test_untagged_alternative_schemas_fail(self):
        with self.assertRaisesRegex(shapes.UnknownShape, "without tags"):
            shapes.dict_schemas(validator("Any", validators=[{"a": string}]))

    def test_a_known_cross_field_check_adds_no_options(self):
        schema = validator("All", validators=[{"a": string}, core_function("mqtt.number", "validate_config")])

        self.assertEqual([("", {"a": string})], shapes.dict_schemas(schema))

    def test_an_unknown_wrapper_beside_the_options_fails_by_class(self):
        wrapper = validator("UnknownWrapper", wrapped={"b": string})
        schema = validator("All", validators=[{"a": string}, wrapper, core_function("mqtt.number", "validate_config")])

        with self.assertRaisesRegex(shapes.UnknownShape, "UnknownWrapper"):
            shapes.dict_schemas(schema)

    def test_an_unknown_check_function_fails_by_name(self):
        schema = validator("All", validators=[{"a": string}, core_function("mqtt.number", "add_more_options")])

        with self.assertRaisesRegex(shapes.UnknownShape, "add_more_options"):
            shapes.dict_schemas(schema)

    def test_only_all_is_read_as_a_conjunction(self):
        schema = validator("SomeOfThese", validators=[{"a": string}])

        with self.assertRaisesRegex(shapes.UnknownShape, "SomeOfThese"):
            shapes.dict_schemas(schema)


@dataclasses.dataclass
class Point:
    x: int


class AnnotationsTest(unittest.TestCase):
    def setUp(self):
        self.structs = []
        self.rules = annotations.Annotations(
            lambda cls: "Colour" if cls is Colour else None,
            lambda cls: self.structs.append(cls) or cls.__name__,
        )

    def type_of(self, annotation):
        return self.rules.type_of(annotation)["type"]

    def test_optional_is_nullable(self):
        self.assertEqual({"type": "float", "nullable": True}, self.rules.type_of(float | None))

    def test_unions(self):
        self.assertEqual("float", self.type_of(int | float))
        self.assertEqual("string", self.type_of(Colour | str))
        self.assertEqual("string", self.type_of(datetime.date | datetime.datetime))
        self.assertEqual("any", self.type_of(str | int))

    def test_collections(self):
        self.assertEqual("list[enum:Colour]", self.type_of(list[Colour]))
        self.assertEqual("map[int]", self.type_of(dict[str, int]))
        self.assertEqual("list[any]", self.type_of(list))

    def test_dataclasses_are_structures(self):
        self.assertEqual("struct:Point", self.type_of(Point))
        self.assertEqual([Point], self.structs)

    def test_a_type_with_no_rule_fails_by_name(self):
        class Handle:
            pass

        with self.assertRaisesRegex(annotations.Unresolved, "Handle"):
            self.type_of(Handle)

    def test_only_none_fails(self):
        with self.assertRaises(annotations.Unresolved):
            self.type_of(None)

    def test_a_type_variable_fails(self):
        with self.assertRaises(annotations.Unresolved):
            self.type_of(typing.TypeVar("T"))


CONSTANTS = {
    "CONF_STATE_TOPIC": "state_topic",
    "CONF_COMMAND_TOPIC": "command_topic",
    "CONF_PAYLOAD_OPEN": "payload_open",
    "CONF_MODES": "modes",
    "Wire.TARGET": "temperature",
    "STATE_ON": "on",
    "STATE_OFF": "off",
}


def resolve(node):
    return CONSTANTS.get(ast.unparse(node))


def parse(code):
    return ast.parse(textwrap.dedent(code))


class SourcesTest(unittest.TestCase):
    def assigned(self, code):
        return sources.assigned_attributes(parse(code).body[0], resolve)

    def test_an_attribute_is_read_through_helpers_and_local_names(self):
        (entry,) = self.assigned(
            """
            def state_attributes(self):
                hass = self.hass
                value = self.native_target
                return {Wire.TARGET: show(hass, value, self.precision)}
            """
        )

        self.assertEqual("temperature", entry["wire"])
        self.assertEqual([["native_target"]], entry["reads"])

    def test_a_choice_between_string_constants_is_text(self):
        (entry,) = self.assigned(
            """
            def state_attributes(self):
                data = {}
                data[Wire.TARGET] = STATE_ON if self.away else STATE_OFF
            """
        )

        self.assertTrue(entry["text"])

    def unread(self, statement):
        code = f"def state_attributes(self):\n    data = {{}}\n    {statement}\n    return data\n"
        return sources.unread_writes(ast.parse(code).body[0], resolve)

    def test_update_with_keywords_names_attributes(self):
        entries = self.assigned(
            """
            def state_attributes(self):
                data = {}
                data.update(battery=self.battery_level)
            """
        )

        self.assertEqual(["battery"], [entry["wire"] for entry in entries])
        self.assertEqual([], self.unread("data.update(battery=self.battery_level)"))

    def test_setdefault_names_an_attribute(self):
        entries = self.assigned(
            """
            def state_attributes(self):
                data = {}
                data.setdefault(Wire.TARGET, self.target)
            """
        )

        self.assertEqual(["temperature"], [entry["wire"] for entry in entries])

    def test_writes_whose_names_cannot_be_read_are_reported(self):
        for statement in (
            "data.update(self._more())",
            "data.update(**self._more)",
            "data[self.key] = self.value",
            "data[self.key] += 1",
            "data.setdefault(self.key, 1)",
            "data |= self._more",
            "data = {self.key: self.value}",
            "data = {**self._more()}",
            "data = {name: 1 for name in self.names}",
            "data = dict(self._more())",
        ):
            with self.subTest(statement):
                (reported,) = self.unread(statement)
                self.assertTrue(reported)

    def test_writes_the_extractor_reads_are_not_reported(self):
        for statement in (
            "data[Wire.TARGET] = self.target",
            "data.update({Wire.TARGET: self.target})",
            "data |= {Wire.TARGET: self.target}",
            "data.update(super().state_attributes)",
            "data = {**super().state_attributes, Wire.TARGET: self.target}",
        ):
            with self.subTest(statement):
                self.assertEqual([], self.unread(statement))

    def test_another_super_property_is_not_taken_as_read(self):
        self.assertEqual(1, len(self.unread("data.update(super().extra_state_attributes)")))

    def test_an_exception_which_matched_nothing_is_named(self):
        known = sources.Exceptions({"a: x[y] = 1": "why", "b: z |= w": "why"})

        self.assertTrue(known.covers("a: x[y] = 1"))
        self.assertFalse(known.covers("c: other"))
        self.assertEqual(["b: z |= w"], known.unused())

    def test_wiring_reads_subscriptions_commands_and_seeds(self):
        wiring = sources.platform_wiring(
            parse(
                """
                class MqttThing:
                    def _setup_from_config(self, config):
                        self._attr_modes = config[CONF_MODES]

                    def _prepare(self):
                        self.add_subscription(CONF_STATE_TOPIC, self._received, {"_attr_is_on"})

                    async def async_open(self):
                        await self._send(self._config[CONF_PAYLOAD_OPEN])

                    async def _send(self, payload):
                        await self.publish(self._config[CONF_COMMAND_TOPIC], payload)
                """
            ),
            resolve,
        )

        self.assertEqual({"state_topic": ["is_on"]}, wiring["subscriptions"])
        # A helper's options come where it is called.
        self.assertEqual({"open": ["command_topic", "payload_open"]}, wiring["commands"])
        self.assertEqual({"modes": "modes"}, wiring["seeds"])

    def test_an_option_standing_in_for_another_is_wiring(self):
        wiring = sources.platform_wiring(
            parse(
                """
                class MqttThing:
                    def _setup_from_config(self, config):
                        state: str | None = config.get(CONF_STATE_TOPIC)
                        self._map = {state or config[CONF_COMMAND_TOPIC]: True}
                        self._modes = config.get(CONF_MODES) or config[CONF_PAYLOAD_OPEN]
                        self._unrelated = self.name or config[CONF_MODES]
                        self._literal = config.get(CONF_MODES) or []
                """
            ),
            resolve,
        )

        self.assertEqual({"state_topic": "command_topic", "modes": "payload_open"}, wiring["fallbacks"])

    def test_an_option_with_two_stand_ins_fails(self):
        tree = parse(
            """
            class MqttThing:
                def _setup_from_config(self, config):
                    self._a = config.get(CONF_MODES) or config[CONF_PAYLOAD_OPEN]
                    self._b = config.get(CONF_MODES) or config[CONF_STATE_TOPIC]
            """
        )

        with self.assertRaisesRegex(ValueError, "modes"):
            sources.platform_wiring(tree, resolve)

    def test_a_subscription_to_something_computed_fails(self):
        tree = parse(
            """
            class MqttThing:
                def _prepare(self):
                    self.add_subscription(self._topic_for(1), self._received, {"_attr_is_on"})
            """
        )

        with self.assertRaisesRegex(ValueError, "_topic_for"):
            sources.platform_wiring(tree, resolve)


if __name__ == "__main__":
    unittest.main()
