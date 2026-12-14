import { AttributeType, HrTime } from './wire-protocol';

/**
 * An attribute value as ingestion accepts it. Anything else becomes JSON text, so that it does
 * not get the whole observation rejected: an array with nulls or of mixed kinds, an object.
 */
export function toAttributeValue(value: unknown): AttributeType {
    if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
        return value;
    }
    if (Array.isArray(value)) {
        const kind = typeof value[0];
        if (value.length === 0 || ((kind === 'string' || kind === 'number' || kind === 'boolean')
                && value.every(item => typeof item === kind))) {
            return value as AttributeType;
        }
    }
    return JSON.stringify(value) ?? String(value);
}

export function hrTimeNow(): HrTime {
    const now = Date.now();
    return [Math.floor(now / 1000), (now % 1000) * 1_000_000];
}

// OTel semconv renamed `deployment.environment` to `deployment.environment.name` in v1.27 (still
// current as of the latest semconv release). Resource detectors and manually-set resources may use
// either depending on how recently they were written, so check both - the newer key first, since a
// Resource that happens to set both (e.g. mid-migration) should prefer the one that will keep
// working as the ecosystem finishes moving off the old key.
export function getDeploymentEnvironment(attrs: Record<string, unknown>): string | undefined {
    return (attrs['deployment.environment.name'] as string | undefined)
        ?? (attrs['deployment.environment'] as string | undefined);
}

// db.system.name values that the current conventions renamed, mapped back to their older
// db.system values. Reporting one name per database keeps its identity stable when an
// application upgrades its instrumentation. (A Map, so names like "constructor" are not found.)
const renamedDbSystems = new Map<string, string>([
    ['microsoft.sql_server', 'mssql'],
    ['oracle.db', 'oracle'],
    ['ibm.db2', 'db2'],
    ['ibm.informix', 'informix'],
    ['h2database', 'h2'],
    ['aws.redshift', 'redshift'],
]);

// SQL databases, as getDbSystem returns them, whose queries are sent to comprehend.dev for analysis.
export const sqlDbSystems: ReadonlySet<string> = new Set([
    'mysql', 'postgresql', 'mssql', 'oracle', 'db2', 'sqlite', 'hsqldb', 'h2',
    'informix', 'cockroachdb', 'redshift', 'tidb', 'trino', 'greenplum', 'clickhouse',
    'other_sql',
]);

// The database system of a span, preferring db.system.name to db.system, with systems the
// current conventions renamed given their older names; undefined if it is not a database operation.
export function getDbSystem(attrs: Record<string, unknown>): string | undefined {
    const system = (attrs['db.system.name'] || attrs['db.system']) as string | undefined;
    if (!system) {
        return undefined;
    }
    return renamedDbSystems.get(system) ?? system;
}

// The query text of a span, preferring db.query.text to db.statement.
export function getDbStatement(attrs: Record<string, unknown>): string | undefined {
    return ((attrs['db.query.text'] || attrs['db.statement']) as string | undefined) || undefined;
}
