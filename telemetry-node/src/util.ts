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
