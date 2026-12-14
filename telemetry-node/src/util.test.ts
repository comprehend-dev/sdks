import { getDbStatement, getDbSystem, sqlDbSystems, toAttributeValue } from './util';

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

describe('getDbSystem', () => {
    it('reads the older and current conventions, preferring the current one', () => {
        expect(getDbSystem({ 'db.system': 'postgresql' })).toBe('postgresql');
        expect(getDbSystem({ 'db.system.name': 'postgresql' })).toBe('postgresql');
        expect(getDbSystem({ 'db.system.name': 'mysql', 'db.system': 'postgresql' })).toBe('mysql');
    });

    it('gives renamed systems their older names', () => {
        expect(getDbSystem({ 'db.system.name': 'microsoft.sql_server' })).toBe('mssql');
        expect(getDbSystem({ 'db.system.name': 'oracle.db' })).toBe('oracle');
        expect(getDbSystem({ 'db.system.name': 'ibm.db2' })).toBe('db2');
        expect(getDbSystem({ 'db.system.name': 'ibm.informix' })).toBe('informix');
        expect(getDbSystem({ 'db.system.name': 'h2database' })).toBe('h2');
        expect(getDbSystem({ 'db.system.name': 'aws.redshift' })).toBe('redshift');
    });

    it('leaves other names alone, including ones that are object properties', () => {
        expect(getDbSystem({ 'db.system.name': 'mongodb' })).toBe('mongodb');
        expect(getDbSystem({ 'db.system.name': 'constructor' })).toBe('constructor');
    });

    it('is undefined without a system', () => {
        expect(getDbSystem({})).toBeUndefined();
        expect(getDbSystem({ 'db.system.name': '' })).toBeUndefined();
    });

    it('treats renamed and catch-all SQL systems as SQL', () => {
        expect(sqlDbSystems.has(getDbSystem({ 'db.system.name': 'microsoft.sql_server' })!)).toBe(true);
        expect(sqlDbSystems.has(getDbSystem({ 'db.system.name': 'other_sql' })!)).toBe(true);
        expect(sqlDbSystems.has(getDbSystem({ 'db.system.name': 'mongodb' })!)).toBe(false);
    });
});

describe('getDbStatement', () => {
    it('reads the older and current conventions, preferring the current one', () => {
        expect(getDbStatement({ 'db.statement': 'SELECT 1' })).toBe('SELECT 1');
        expect(getDbStatement({ 'db.query.text': 'SELECT 2' })).toBe('SELECT 2');
        expect(getDbStatement({ 'db.query.text': 'SELECT 2', 'db.statement': 'SELECT 1' })).toBe('SELECT 2');
        expect(getDbStatement({})).toBeUndefined();
    });
});
