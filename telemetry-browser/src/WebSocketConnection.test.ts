import { WebSocketConnection } from './WebSocketConnection';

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

    constructor(public url: string) {
        // Simulate async connection
        setTimeout(() => {
            this.readyState = MockWebSocket.OPEN;
            this.onopen?.(new Event('open'));
        }, 10);
    }

    send(data: string) {
        if (this.readyState !== MockWebSocket.OPEN) {
            throw new Error('WebSocket is not open');
        }
    }

    close() {
        this.readyState = MockWebSocket.CLOSED;
        this.onclose?.(new CloseEvent('close', { code: 1000, reason: 'Normal closure' }));
    }

    simulateError() {
        this.onerror?.(new Event('error'));
    }

    simulateClose(code: number, reason: string) {
        this.readyState = MockWebSocket.CLOSED;
        this.onclose?.(new CloseEvent('close', { code, reason }));
    }
}

// Mock global WebSocket
(global as any).WebSocket = MockWebSocket;

describe('WebSocketConnection', () => {
    let debugMessages: string[];
    const mockDebug = (message: string) => {
        debugMessages.push(message);
    };

    beforeEach(() => {
        debugMessages = [];
        jest.clearAllTimers();
        jest.useFakeTimers();
    });

    afterEach(() => {
        jest.useRealTimers();
    });

    it('should connect successfully', async () => {
        const connection = new WebSocketConnection('test-org', 'test-token', mockDebug);
        
        // Wait for connection to open
        jest.advanceTimersByTime(20);

        expect(debugMessages).toContain('WebSocket connected');
    });

    it('should queue messages when not connected', () => {
        const connection = new WebSocketConnection('test-org', 'test-token', mockDebug);
        
        // Send message before connection is open
        connection.sendMessage({
            event: 'new-entity',
            type: 'service',
            hash: 'test-hash'
        });

        expect(debugMessages).toContain('WebSocket not ready, queuing message');
    });

    it('should handle connection close and attempt reconnection', () => {
        const connection = new WebSocketConnection('test-org', 'test-token', mockDebug);
        
        // Wait for initial connection
        jest.advanceTimersByTime(20);
        
        // Simulate connection close
        const ws = (connection as any).ws as MockWebSocket;
        ws.simulateClose(1006, 'Connection lost');

        expect(debugMessages.some(msg => msg.includes('WebSocket closed'))).toBeTruthy();
        expect(debugMessages.some(msg => msg.includes('Reconnecting in'))).toBeTruthy();
    });

    it('should close connection cleanly', () => {
        const connection = new WebSocketConnection('test-org', 'test-token', mockDebug);
        
        // Wait for connection to open
        jest.advanceTimersByTime(20);

        connection.close();

        expect(debugMessages.some(msg => msg.includes('WebSocket closed'))).toBeTruthy();
    });
});