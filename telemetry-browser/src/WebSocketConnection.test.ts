import { MAX_PENDING_MESSAGES, MAX_PENDING_OBSERVED, SDK_NAME, SDK_VERSION, WebSocketConnection, reconnectDelay } from './WebSocketConnection';

describe('reconnectDelay', () => {
    it('doubles up to a minute, half of it random', () => {
        expect(reconnectDelay(0, 1006, () => 0)).toBe(500);
        expect(reconnectDelay(3, 1011, () => 1)).toBe(8000);
        expect(reconnectDelay(10, 1006, () => 1)).toBe(60_000);
    });

    it('starts at a minute and goes up to ten minutes when the key or init is refused', () => {
        expect(reconnectDelay(0, 1008, () => 1)).toBe(60_000);
        expect(reconnectDelay(3, 1002, () => 1)).toBe(8 * 60_000);
        expect(reconnectDelay(10, 1008, () => 1)).toBe(10 * 60_000);
    });
});

// Mock WebSocket
class MockWebSocket {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSING = 2;
    static CLOSED = 3;

    public readyState = MockWebSocket.CONNECTING;
    public onopen: ((event: Event) => void) | null = null;
    public onmessage: ((event: MessageEvent) => void) | null = null;
    public onclose: ((event: CloseEvent) => void) | null = null;
    public onerror: ((event: Event) => void) | null = null;
    public sent: string[] = [];

    constructor(public url: string) {
        setTimeout(() => {
            this.readyState = MockWebSocket.OPEN;
            this.onopen?.(new Event('open'));
        }, 10);
    }

    send(data: string) {
        if (this.readyState !== MockWebSocket.OPEN) {
            throw new Error('WebSocket is not open');
        }
        this.sent.push(data);
    }

    close() {
        this.readyState = MockWebSocket.CLOSED;
        this.onclose?.(new CloseEvent('close', { code: 1000, reason: 'Normal closure' }));
    }

    simulateMessage(data: any) {
        this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(data) }));
    }

    simulateClose(code: number, reason: string) {
        this.readyState = MockWebSocket.CLOSED;
        this.onclose?.(new CloseEvent('close', { code, reason }));
    }
}

(global as any).WebSocket = MockWebSocket;

describe('WebSocketConnection', () => {
    let logMessages: string[];
    const mockLogger = (message: string) => {
        logMessages.push(message);
    };

    beforeEach(() => {
        logMessages = [];
        jest.clearAllTimers();
        jest.useFakeTimers();
    });

    afterEach(() => {
        jest.useRealTimers();
    });

    it('should connect and send init with protocol version 2', () => {
        const connection = new WebSocketConnection({
            organization: 'test-org',
            token: 'test-token',
            logger: mockLogger,
        });

        jest.advanceTimersByTime(20);

        expect(logMessages).toContain('WebSocket connected. Sending init/auth message.');
        const ws = (connection as any).ws as MockWebSocket;
        expect(ws.sent.length).toBe(1);
        const initMsg = JSON.parse(ws.sent[0]);
        expect(initMsg).toMatchObject({
            event: 'init',
            protocolVersion: 2,
            token: 'test-token',
        });
    });

    it('should call onAuthorized when ack-authorized received', () => {
        const onAuthorized = jest.fn();
        const connection = new WebSocketConnection({
            organization: 'test-org',
            token: 'test-token',
            logger: mockLogger,
            onAuthorized,
        });

        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;
        ws.simulateMessage({ type: 'ack-authorized', customMetrics: [] });

        expect(onAuthorized).toHaveBeenCalledWith({ type: 'ack-authorized', customMetrics: [] });
    });

    it('should queue entities before auth and replay after auth', () => {
        const connection = new WebSocketConnection({
            organization: 'test-org',
            token: 'test-token',
            logger: mockLogger,
        });

        // Send entity before connection
        connection.sendMessage({
            event: 'new-entity',
            type: 'service',
            hash: 'svc-hash',
            name: 'my-service',
        } as any);

        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;

        // At this point only init was sent (entity queued because not authorized yet)
        expect(ws.sent.length).toBe(1);

        // Authorize
        ws.simulateMessage({ type: 'ack-authorized', customMetrics: [] });

        // Entity should be replayed
        const entityMessages = ws.sent.filter(s => {
            const msg = JSON.parse(s);
            return msg.event === 'new-entity';
        });
        expect(entityMessages.length).toBe(1);
    });

    it('should handle ack-observed by removing from unacknowledged', () => {
        const connection = new WebSocketConnection({
            organization: 'test-org',
            token: 'test-token',
            logger: mockLogger,
        });

        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;
        ws.simulateMessage({ type: 'ack-authorized', customMetrics: [] });

        connection.sendMessage({
            event: 'new-entity',
            type: 'service',
            hash: 'svc-hash',
            name: 'my-service',
        } as any);

        // Acknowledge it
        ws.simulateMessage({ type: 'ack-observed', hash: 'svc-hash' });

        // Verify it was removed from unacknowledged
        expect((connection as any).pendingObserved.count).toBe(0);
    });

    it('replays entities first and does not let a flood of telemetry push them out', () => {
        const connection = new WebSocketConnection({ organization: 'test-org', token: 'test-token', logger: mockLogger });
        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;

        connection.sendMessage({ event: 'cumulative', seq: 1, data: [] });
        connection.sendMessage({ event: 'new-entity', type: 'service', hash: 'svc', name: 'svc' } as any);
        for (let seq = 2; seq <= MAX_PENDING_MESSAGES * 2; seq++) {
            connection.sendMessage({ event: 'cumulative', seq, data: [] });
        }

        ws.sent = [];
        ws.simulateMessage({ type: 'ack-authorized', customMetrics: [] });
        const replayed = ws.sent.map(s => JSON.parse(s));
        expect(replayed[0].hash).toBe('svc');
        expect(replayed.length).toBe(1 + MAX_PENDING_MESSAGES);
    });

    it('keeps at most MAX_PENDING_OBSERVED entities and interactions, dropping the oldest', () => {
        const connection = new WebSocketConnection({ organization: 'test-org', token: 'test-token', logger: mockLogger });
        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;

        for (let i = 1; i <= MAX_PENDING_OBSERVED + 3; i++) {
            connection.sendMessage({ event: 'new-entity', type: 'service', hash: `svc${i}`, name: 'svc' } as any);
        }
        expect(logMessages.some(m =>
            m.startsWith('Dropped 1 unacknowledged entity or interaction message(s)'))).toBe(true);

        ws.sent = [];
        ws.simulateMessage({ type: 'ack-authorized', customMetrics: [] });
        const hashes = ws.sent.map(s => JSON.parse(s).hash);
        expect(hashes.length).toBe(MAX_PENDING_OBSERVED);
        expect(hashes[0]).toBe('svc4');
    });

    it('keeps at most MAX_PENDING_MESSAGES while not authorized, dropping the oldest', () => {
        const connection = new WebSocketConnection({ organization: 'test-org', token: 'test-token', logger: mockLogger });
        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;

        for (let seq = 1; seq <= MAX_PENDING_MESSAGES + 3; seq++) {
            connection.sendMessage({ event: 'cumulative', seq, data: [] });
        }
        expect(logMessages.some(m => m.startsWith('Dropped 1 unacknowledged message(s)'))).toBe(true);

        ws.sent = [];
        ws.simulateMessage({ type: 'ack-authorized', customMetrics: [] });
        const seqs = ws.sent.map(s => JSON.parse(s).seq);
        expect(seqs.length).toBe(MAX_PENDING_MESSAGES);
        expect(seqs[0]).toBe(4);
    });

    it('logs the warning of an ack and does not send the rejected message again', () => {
        const connection = new WebSocketConnection({ organization: 'test-org', token: 'test-token', logger: mockLogger });
        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;
        ws.simulateMessage({ type: 'ack-authorized', customMetrics: [] });

        connection.sendMessage({ event: 'cumulative', seq: 7, data: [] });
        ws.simulateMessage({ type: 'ack-cumulative', seq: 7, warning: 'Rejected the message: data[0] is not a number' });

        expect(logMessages).toContain('Ingestion rejected part of a message: Rejected the message: data[0] is not a number');
        expect((connection as any).pending.count).toBe(0);
    });

    it('sends its name and version in the init, the version kept in step with package.json', () => {
        expect(SDK_VERSION).toBe(require('../package.json').version);
        expect(SDK_NAME).toBe(require('../package.json').name);

        const connection = new WebSocketConnection({ organization: 'test-org', token: 'test-token' });
        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;
        expect(JSON.parse(ws.sent[0]).sdk).toEqual({ name: SDK_NAME, version: SDK_VERSION });
    });

    it('waits longer after each failed attempt, and minutes after the key is refused', () => {
        const randomSpy = jest.spyOn(Math, 'random').mockReturnValue(1);
        const connection = new WebSocketConnection({ organization: 'test-org', token: 'test-token', logger: mockLogger });
        jest.advanceTimersByTime(20);

        for (let i = 0; i < 3; i++) {
            ((connection as any).ws as MockWebSocket).simulateClose(1006, '');
            jest.advanceTimersByTime(10_000);
        }
        ((connection as any).ws as MockWebSocket).simulateClose(1008, 'Authorization failed');
        const delays = logMessages.filter(m => m.startsWith('Reconnecting in'));
        expect(delays).toEqual([
            'Reconnecting in 1000ms...', 'Reconnecting in 2000ms...', 'Reconnecting in 4000ms...',
            'Reconnecting in 480000ms...',
        ]);
        connection.close();
        randomSpy.mockRestore();
    });

    it('should handle custom-metric-change', () => {
        const onCustomMetricChange = jest.fn();
        const connection = new WebSocketConnection({
            organization: 'test-org',
            token: 'test-token',
            logger: mockLogger,
            onCustomMetricChange,
        });

        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;
        ws.simulateMessage({
            type: 'custom-metric-change',
            customMetrics: [{ type: 'span', rule: { kind: 'type', value: 'client' }, subject: 'sub' }]
        });

        expect(onCustomMetricChange).toHaveBeenCalledWith([
            { type: 'span', rule: { kind: 'type', value: 'client' }, subject: 'sub' }
        ]);
    });

    it('should generate incrementing seq numbers', () => {
        const connection = new WebSocketConnection({
            organization: 'test-org',
            token: 'test-token',
        });

        expect(connection.nextSeq()).toBe(1);
        expect(connection.nextSeq()).toBe(2);
        expect(connection.nextSeq()).toBe(3);
    });

    it('should reconnect on close', () => {
        const connection = new WebSocketConnection({
            organization: 'test-org',
            token: 'test-token',
            logger: mockLogger,
        });

        jest.advanceTimersByTime(20);
        const ws = (connection as any).ws as MockWebSocket;
        ws.simulateClose(1006, 'Connection lost');

        expect(logMessages.some(msg => msg.includes('Reconnecting in'))).toBeTruthy();
    });

    it('should replay contexts on reconnect', () => {
        const connection = new WebSocketConnection({
            organization: 'test-org',
            token: 'test-token',
            logger: mockLogger,
        });

        jest.advanceTimersByTime(20);
        const ws1 = (connection as any).ws as MockWebSocket;
        ws1.simulateMessage({ type: 'ack-authorized', customMetrics: [] });

        // Set application context
        connection.setApplicationContext('svc-hash', 'corr-id', 'http://example.com', { key: 'val' });

        // Simulate disconnect
        ws1.simulateClose(1006, 'gone');

        // Advance past reconnect delay
        jest.advanceTimersByTime(1100);
        const ws2 = (connection as any).ws as MockWebSocket;

        // Authorize on new connection
        ws2.simulateMessage({ type: 'ack-authorized', customMetrics: [] });

        // Application context should be replayed
        const contextMessages = ws2.sent.filter(s => {
            const msg = JSON.parse(s);
            return msg.event === 'context-start' && msg.type === 'application';
        });
        expect(contextMessages.length).toBe(1);
        const ctx = JSON.parse(contextMessages[0]);
        expect(ctx).toMatchObject({
            event: 'context-start',
            type: 'application',
            serviceEntityHash: 'svc-hash',
            correlationId: 'corr-id',
        });
    });

    it('should not reconnect after close()', () => {
        const connection = new WebSocketConnection({
            organization: 'test-org',
            token: 'test-token',
            logger: mockLogger,
        });

        jest.advanceTimersByTime(20);

        connection.close();
        logMessages.length = 0;

        jest.advanceTimersByTime(5000);
        expect(logMessages.filter(msg => msg.includes('Attempting to connect')).length).toBe(0);
    });

    describe('view context', () => {
        it('should start and end view', () => {
            const connection = new WebSocketConnection({
                organization: 'test-org',
                token: 'test-token',
                logger: mockLogger,
            });

            jest.advanceTimersByTime(20);
            const ws = (connection as any).ws as MockWebSocket;
            ws.simulateMessage({ type: 'ack-authorized', customMetrics: [] });

            connection.startView('http://example.com/page1');

            const viewStart = ws.sent.find(s => {
                const msg = JSON.parse(s);
                return msg.event === 'context-start' && msg.type === 'view';
            });
            expect(viewStart).toBeDefined();
            expect(JSON.parse(viewStart!)).toMatchObject({
                type: 'view',
                url: 'http://example.com/page1',
            });

            connection.endView();

            const viewEnd = ws.sent.find(s => {
                const msg = JSON.parse(s);
                return msg.event === 'context-end';
            });
            expect(viewEnd).toBeDefined();
        });
    });

    describe('user flow context', () => {
        it('should start and end user flow', () => {
            const connection = new WebSocketConnection({
                organization: 'test-org',
                token: 'test-token',
                logger: mockLogger,
            });

            jest.advanceTimersByTime(20);
            const ws = (connection as any).ws as MockWebSocket;
            ws.simulateMessage({ type: 'ack-authorized', customMetrics: [] });

            connection.startUserFlow('edit-task', 'corr-123', { foo: 'bar' });

            const userFlowStart = ws.sent.find(s => {
                const msg = JSON.parse(s);
                return msg.event === 'context-start' && msg.type === 'user-flow';
            });
            expect(userFlowStart).toBeDefined();
            expect(JSON.parse(userFlowStart!)).toMatchObject({
                type: 'user-flow',
                userFlowId: 'edit-task',
                correlationId: 'corr-123',
                attributes: { foo: 'bar' },
            });

            connection.endUserFlow();

            const userFlowEnd = ws.sent.filter(s => {
                const msg = JSON.parse(s);
                return msg.event === 'context-end';
            });
            expect(userFlowEnd.length).toBe(1);
        });
    });
});
