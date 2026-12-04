import { toAttributeValue } from './util';

describe('toAttributeValue', () => {
    it('keeps primitives and arrays of one kind of primitive', () => {
        expect(toAttributeValue('a')).toBe('a');
        expect(toAttributeValue(3)).toBe(3);
        expect(toAttributeValue(false)).toBe(false);
        expect(toAttributeValue(['stop', 'length'])).toEqual(['stop', 'length']);
        expect(toAttributeValue([1, 2])).toEqual([1, 2]);
        expect(toAttributeValue([])).toEqual([]);
    });

    it('turns what ingestion would reject into JSON text', () => {
        expect(toAttributeValue(['a', null])).toBe('["a",null]');
        expect(toAttributeValue(['a', 1])).toBe('["a",1]');
        expect(toAttributeValue({ a: 1 })).toBe('{"a":1}');
        expect(toAttributeValue(null)).toBe('null');
    });
});
