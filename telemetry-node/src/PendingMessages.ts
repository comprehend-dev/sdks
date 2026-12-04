/**
 * Messages sent but not yet acknowledged, kept to send again after a reconnect, oldest first.
 *
 * Bounded by count and by size: while ingestion is unreachable the host keeps producing
 * telemetry, and holding all of it would grow the application's memory without limit. Losing the
 * oldest telemetry is the lesser harm.
 */
export class PendingMessages {
    // key → the message as sent, serialized once
    private readonly entries = new Map<string, string>();
    // Sum of the serialized lengths: UTF-16 units, close to bytes for JSON
    private size = 0;

    constructor(private readonly maxMessages: number, private readonly maxSize: number) {}

    /** Adds a message; returns how many of the oldest ones were dropped to make room. */
    add(key: string, json: string): number {
        this.remove(key);
        this.entries.set(key, json);
        this.size += json.length;
        let dropped = 0;
        while (this.entries.size > this.maxMessages || this.size > this.maxSize) {
            const oldest = this.entries.keys().next().value as string;
            this.remove(oldest);
            dropped++;
        }
        return dropped;
    }

    ack(key: string): void {
        this.remove(key);
    }

    values(): IterableIterator<string> {
        return this.entries.values();
    }

    get count(): number {
        return this.entries.size;
    }

    private remove(key: string): void {
        const json = this.entries.get(key);
        if (json !== undefined) {
            this.entries.delete(key);
            this.size -= json.length;
        }
    }
}
