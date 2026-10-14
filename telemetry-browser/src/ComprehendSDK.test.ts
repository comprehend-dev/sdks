import { ComprehendSDK } from './ComprehendSDK';
import { WebSocketConnection } from './WebSocketConnection';

// Mock WebSocketConnection
jest.mock('./WebSocketConnection');
const MockedWebSocketConnection = WebSocketConnection as jest.MockedClass<typeof WebSocketConnection>;

const SESSION_STORAGE_KEY = 'comprehend-user-flow';

describe('ComprehendSDK', () => {
    let mockConnection: {
        setApplicationContext: jest.Mock;
        startView: jest.Mock;
        endView: jest.Mock;
        startUserFlow: jest.Mock;
        endUserFlow: jest.Mock;
        setSession: jest.Mock;
        sendEndContext: jest.Mock;
        sendMessage: jest.Mock;
        nextSeq: jest.Mock;
        close: jest.Mock;
    };

    beforeEach(() => {
        jest.clearAllMocks();
        sessionStorage.clear();

        mockConnection = {
            setApplicationContext: jest.fn(),
            startView: jest.fn(),
            endView: jest.fn(),
            startUserFlow: jest.fn(),
            endUserFlow: jest.fn(),
            setSession: jest.fn(),
            sendEndContext: jest.fn(),
            sendMessage: jest.fn(),
            nextSeq: jest.fn(() => 1),
            close: jest.fn(),
        };
        MockedWebSocketConnection.mockImplementation(() => mockConnection as any);
    });

    it('should create connection with correct options', () => {
        new ComprehendSDK({
            organization: 'test-org',
            token: 'test-token',
            serviceName: 'my-app',
        });

        expect(MockedWebSocketConnection).toHaveBeenCalledTimes(1);
        const constructorArgs = MockedWebSocketConnection.mock.calls[0][0];
        expect(constructorArgs.organization).toBe('test-org');
        expect(constructorArgs.token).toBe('test-token');
    });

    it('should set application context on construction', () => {
        new ComprehendSDK({
            organization: 'test-org',
            token: 'test-token',
            serviceName: 'my-app',
        });

        expect(mockConnection.setApplicationContext).toHaveBeenCalledTimes(1);
        const args = mockConnection.setApplicationContext.mock.calls[0];
        expect(args[0]).toEqual(expect.any(String)); // serviceEntityHash
        expect(args[1]).toEqual(expect.any(String)); // correlationId
    });

    it('should start initial view', () => {
        new ComprehendSDK({
            organization: 'test-org',
            token: 'test-token',
            serviceName: 'my-app',
        });

        expect(mockConnection.startView).toHaveBeenCalledTimes(1);
    });

    it('should return span processor', () => {
        const sdk = new ComprehendSDK({
            organization: 'test-org',
            token: 'test-token',
            serviceName: 'my-app',
        });

        const sp = sdk.getSpanProcessor();
        expect(sp).toBeDefined();
        // Should return same instance on second call
        expect(sdk.getSpanProcessor()).toBe(sp);
    });

    it('should return metrics exporter', () => {
        const sdk = new ComprehendSDK({
            organization: 'test-org',
            token: 'test-token',
            serviceName: 'my-app',
        });

        const me = sdk.getMetricsExporter();
        expect(me).toBeDefined();
        expect(sdk.getMetricsExporter()).toBe(me);
    });

    describe('user flow management', () => {
        it('should start user flow', () => {
            const sdk = new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            sdk.startUserFlow('editing');

            expect(mockConnection.startUserFlow).toHaveBeenCalledWith(
                'editing',
                expect.any(String), // correlationId
                undefined,
            );
        });

        it('should end current user flow before starting new one', () => {
            const sdk = new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            sdk.startUserFlow('editing');
            sdk.startUserFlow('reviewing');

            expect(mockConnection.endUserFlow).toHaveBeenCalledTimes(1);
            expect(mockConnection.startUserFlow).toHaveBeenCalledTimes(2);
        });

        it('should end user flow', () => {
            const sdk = new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            sdk.startUserFlow('editing');
            sdk.endUserFlow();

            expect(mockConnection.endUserFlow).toHaveBeenCalledTimes(1);
        });

        it('should persist session user flow to sessionStorage', () => {
            const sdk = new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            sdk.startUserFlow('editing', undefined, 'session');

            const stored = sessionStorage.getItem(SESSION_STORAGE_KEY);
            expect(stored).not.toBeNull();
            const parsed = JSON.parse(stored!);
            expect(parsed.userFlowId).toBe('editing');
            expect(parsed.correlationId).toEqual(expect.any(String));
        });

        it('should clear session user flow on end', () => {
            const sdk = new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            sdk.startUserFlow('editing', undefined, 'session');
            expect(sessionStorage.getItem(SESSION_STORAGE_KEY)).not.toBeNull();

            sdk.endUserFlow();
            expect(sessionStorage.getItem(SESSION_STORAGE_KEY)).toBeNull();
        });

        it('should resume persisted user flow from sessionStorage', () => {
            sessionStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify({
                correlationId: 'persisted-corr',
                userFlowId: 'persisted-task',
            }));

            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            expect(mockConnection.startUserFlow).toHaveBeenCalledWith(
                'persisted-task',
                'persisted-corr',
            );
        });
    });

    describe('shutdown', () => {
        it('should end contexts and close connection', async () => {
            const sdk = new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            await sdk.shutdown();

            expect(mockConnection.endView).toHaveBeenCalled();
            expect(mockConnection.close).toHaveBeenCalled();
        });

        it('should end user flow on shutdown', async () => {
            const sdk = new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            sdk.startUserFlow('editing');
            await sdk.shutdown();

            expect(mockConnection.endUserFlow).toHaveBeenCalled();
        });
    });

    describe('view attributes', () => {
        it('should pass sync viewAttributes result to startView', () => {
            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
                viewAttributes: (url) => {
                    const path = new URL(url).pathname;
                    const parts = path.split('/').filter(Boolean);
                    return { section: parts[0] || 'home' };
                },
            });

            expect(mockConnection.startView).toHaveBeenCalledWith(
                expect.any(String),
                expect.objectContaining({ section: expect.any(String) }),
            );
        });

        it('should pass async viewAttributes result to startView', async () => {
            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
                viewAttributes: async (url) => {
                    return { org: 'acme' };
                },
            });

            // Initial startView is deferred via promise
            await Promise.resolve();

            expect(mockConnection.startView).toHaveBeenCalledWith(
                expect.any(String),
                { org: 'acme' },
            );
        });

        it('should call viewAttributes on navigation', () => {
            const viewAttrsFn = jest.fn().mockReturnValue({ page: 'dashboard' });

            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
                viewAttributes: viewAttrsFn,
            });

            // Initial call
            expect(viewAttrsFn).toHaveBeenCalledTimes(1);

            // Simulate navigation
            history.pushState({}, '', '/dashboard');

            expect(viewAttrsFn).toHaveBeenCalledTimes(2);
            // Second startView should have the attributes
            expect(mockConnection.startView).toHaveBeenLastCalledWith(
                expect.any(String),
                { page: 'dashboard' },
            );
        });

        it('should start view without attributes when viewAttributes not provided', () => {
            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            // startView called with just the URL (no attributes arg)
            expect(mockConnection.startView).toHaveBeenCalledWith(expect.any(String));
        });

        it('should still start view if async viewAttributes rejects', async () => {
            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
                viewAttributes: async () => {
                    throw new Error('failed');
                },
            });

            // Let the rejection handler run
            await Promise.resolve();
            await Promise.resolve();

            expect(mockConnection.startView).toHaveBeenCalledWith(expect.any(String));
        });
    });

    describe('URL redaction', () => {
        const redactUrl = (url: string) => {
            const parsed = new URL(url);
            parsed.searchParams.delete('code');
            return parsed.toString();
        };

        afterEach(() => {
            window.history.replaceState({}, '', '/');
        });

        it('should redact the URL of the application context and initial view', () => {
            window.history.replaceState({}, '', '/callback?code=secret&tab=1');
            const viewAttrsFn = jest.fn().mockReturnValue({});

            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
                viewAttributes: viewAttrsFn,
                redactUrl,
            });

            expect(mockConnection.setApplicationContext.mock.calls[0][2]).toBe('http://localhost/callback?tab=1');
            expect(mockConnection.startView.mock.calls[0][0]).toBe('http://localhost/callback?tab=1');
            expect(viewAttrsFn).toHaveBeenCalledWith('http://localhost/callback?tab=1');
        });

        it('should redact the URL on navigation', () => {
            const sdk = new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
                redactUrl,
            });

            history.pushState({}, '', '/callback?code=secret');

            expect(mockConnection.startView).toHaveBeenLastCalledWith('http://localhost/callback');
            sdk.shutdown();
        });

        it('should send the URL as it is without redactUrl', () => {
            window.history.replaceState({}, '', '/callback?code=secret');

            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            expect(mockConnection.startView).toHaveBeenCalledWith('http://localhost/callback?code=secret');
        });
    });

    describe('page visibility', () => {
        it('should end view when page becomes hidden', () => {
            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            mockConnection.endView.mockClear();

            Object.defineProperty(document, 'visibilityState', { value: 'hidden', configurable: true });
            document.dispatchEvent(new Event('visibilitychange'));

            expect(mockConnection.endView).toHaveBeenCalledTimes(1);
        });

        it('should start new view when page becomes visible again', () => {
            new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            mockConnection.startView.mockClear();

            Object.defineProperty(document, 'visibilityState', { value: 'visible', configurable: true });
            document.dispatchEvent(new Event('visibilitychange'));

            expect(mockConnection.startView).toHaveBeenCalledTimes(1);
        });
    });

    describe('custom metrics distribution', () => {
        it('should distribute custom metrics to span processor', () => {
            const sdk = new ComprehendSDK({
                organization: 'test-org',
                token: 'test-token',
                serviceName: 'my-app',
            });

            const sp = sdk.getSpanProcessor();
            const updateSpy = jest.spyOn(sp, 'updateCustomMetrics');

            // Trigger onAuthorized callback
            const constructorArgs = MockedWebSocketConnection.mock.calls[0][0];
            constructorArgs.onAuthorized!({
                type: 'ack-authorized' as const,
                customMetrics: [{ type: 'span' as const, rule: { kind: 'type' as const, value: 'client' as const }, subject: 'sub' }],
            });

            expect(updateSpy).toHaveBeenCalledWith([
                { type: 'span', rule: { kind: 'type', value: 'client' }, subject: 'sub' },
            ]);
        });
    });
});
