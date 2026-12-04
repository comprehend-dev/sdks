import { PendingMessages } from './PendingMessages';

describe('PendingMessages', () => {
    it('keeps messages oldest first and forgets acked ones', () => {
        const pending = new PendingMessages(10, 1000);
        pending.add('hash:a', '{"a":1}');
        pending.add('seq:1', '{"s":1}');
        pending.add('seq:2', '{"s":2}');
        pending.ack('seq:1');
        expect([...pending.values()]).toEqual(['{"a":1}', '{"s":2}']);
    });

    it('drops the oldest messages beyond the count limit', () => {
        const pending = new PendingMessages(2, 1000);
        expect(pending.add('seq:1', 'one')).toBe(0);
        expect(pending.add('seq:2', 'two')).toBe(0);
        expect(pending.add('seq:3', 'three')).toBe(1);
        expect([...pending.values()]).toEqual(['two', 'three']);
    });

    it('drops the oldest messages beyond the size limit', () => {
        const pending = new PendingMessages(100, 10);
        pending.add('seq:1', '12345');
        pending.add('seq:2', '12345');
        expect(pending.add('seq:3', '123')).toBe(1);
        expect([...pending.values()]).toEqual(['12345', '123']);
        // A message bigger than the whole limit is not kept at all.
        expect(pending.add('seq:4', '12345678901')).toBe(3);
        expect(pending.count).toBe(0);
    });

    it('replaces a message sent again under the same key', () => {
        const pending = new PendingMessages(2, 1000);
        pending.add('hash:a', 'old');
        pending.add('hash:a', 'new');
        expect([...pending.values()]).toEqual(['new']);
    });
});
