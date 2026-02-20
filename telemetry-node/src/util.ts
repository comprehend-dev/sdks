import { HrTime } from './wire-protocol';

export function hrTimeNow(): HrTime {
    const now = Date.now();
    return [Math.floor(now / 1000), (now % 1000) * 1_000_000];
}
