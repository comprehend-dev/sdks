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
