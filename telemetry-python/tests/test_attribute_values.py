"""Tests for turning attribute values into ones ingestion accepts."""

from comprehend_telemetry.wire_protocol import to_attribute_value


def test_keeps_primitives_and_sequences_of_one_kind():
    assert to_attribute_value('a') == 'a'
    assert to_attribute_value(3) == 3
    assert to_attribute_value(1.5) == 1.5
    assert to_attribute_value(False) is False
    assert to_attribute_value(('stop', 'length')) == ['stop', 'length']
    assert to_attribute_value([1, 2.5]) == [1, 2.5]
    assert to_attribute_value([]) == []


def test_turns_what_ingestion_would_reject_into_json_text():
    assert to_attribute_value(['a', None]) == '["a",null]'
    assert to_attribute_value(['a', 1]) == '["a",1]'
    assert to_attribute_value([True, 1]) == '[true,1]'
    assert to_attribute_value({'a': 1}) == '{"a":1}'
