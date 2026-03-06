import { ComprehendDevSpanProcessor, matchSpanRule } from './ComprehendDevSpanProcessor';
import { WebSocketConnection } from './WebSocketConnection';
import { SpanKind, SpanStatusCode } from '@opentelemetry/api';
import { ReadableSpan } from '@opentelemetry/sdk-trace-web';
import { resourceFromAttributes } from '@opentelemetry/resources';

// Mock WebSocketConnection
jest.mock('./WebSocketConnection');

describe('ComprehendDevSpanProcessor', () => {
    let processor: ComprehendDevSpanProcessor;
    let mockConnection: {
        sendMessage: jest.Mock;
        nextSeq: jest.Mock;
        close: jest.Mock;
    };
    let seqCounter: number;

    beforeEach(() => {
        jest.clearAllMocks();
        seqCounter = 1;
        mockConnection = {
            sendMessage: jest.fn(),
            nextSeq: jest.fn(() => seqCounter++),
            close: jest.fn(),
        };

        processor = new ComprehendDevSpanProcessor(mockConnection as any);
    });

    const createMockSpan = (overrides: Partial<ReadableSpan> = {}): ReadableSpan => ({
        name: 'test-span',
        spanContext: () => ({
            traceId: 'trace-123',
            spanId: 'span-123',
            traceFlags: 0
        }),
        kind: SpanKind.CLIENT,
        startTime: [1234567890, 123456789] as [number, number],
        endTime: [1234567891, 123456789] as [number, number],
        duration: [1, 0] as [number, number],
        status: { code: SpanStatusCode.OK },
        attributes: {},
        events: [],
        links: [],
        resource: resourceFromAttributes({
            'service.name': 'test-service'
        }),
        instrumentationScope: { name: 'test', version: '1.0.0' },
        droppedAttributesCount: 0,
        droppedEventsCount: 0,
        droppedLinksCount: 0,
        ended: true,
        ...overrides
    });

    describe('onEnd', () => {
        it('should ignore spans without service name', () => {
            const span = createMockSpan({
                resource: resourceFromAttributes({})
            });

            processor.onEnd(span);

            expect(mockConnection.sendMessage).not.toHaveBeenCalled();
        });

        it('should discover service and report trace span for non-client spans', () => {
            const span = createMockSpan({
                kind: SpanKind.SERVER
            });

            processor.onEnd(span);

            // Service discovery + trace span = 2 calls
            expect(mockConnection.sendMessage).toHaveBeenCalledWith({
                event: 'new-entity',
                type: 'service',
                hash: expect.any(String),
                name: 'test-service'
            });

            // Trace span message
            const traceSpanCall = mockConnection.sendMessage.mock.calls.find(call =>
                call[0].event === 'tracespans'
            );
            expect(traceSpanCall).toBeDefined();
            expect(traceSpanCall![0]).toMatchObject({
                event: 'tracespans',
                data: [{
                    trace: 'trace-123',
                    span: 'span-123',
                    name: 'test-span',
                }]
            });
        });

        it('should process HTTP client spans with spanId and traceId', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'http.url': 'https://api.example.com/users',
                    'http.method': 'GET',
                    'http.status_code': 200
                }
            });

            processor.onEnd(span);

            // service + http-service + interaction + observation + tracespan = 5
            expect(mockConnection.sendMessage).toHaveBeenCalledTimes(5);

            // Check observation includes spanId and traceId
            const observationCall = mockConnection.sendMessage.mock.calls.find(call =>
                call[0].event === 'observations'
            );
            expect(observationCall![0].observations[0]).toMatchObject({
                type: 'http-client',
                spanId: 'span-123',
                traceId: 'trace-123',
                path: '/users',
                method: 'GET',
                status: 200,
            });
        });

        it('should send observation for HTTP client span', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'http.url': 'https://api.example.com/users',
                    'http.method': 'POST',
                    'http.status_code': 201,
                    'http.request_content_length': 100,
                    'http.response_content_length': 50
                },
                duration: [0, 500000000] as [number, number]
            });

            processor.onEnd(span);

            const observationCall = mockConnection.sendMessage.mock.calls.find(call =>
                call[0].event === 'observations'
            );

            expect(observationCall).toBeDefined();
            expect(observationCall![0]).toMatchObject({
                event: 'observations',
                observations: [{
                    type: 'http-client',
                    subject: expect.any(String),
                    spanId: 'span-123',
                    traceId: 'trace-123',
                    timestamp: [1234567890, 123456789],
                    path: '/users',
                    method: 'POST',
                    status: 201,
                    duration: [0, 500000000],
                    requestBytes: 100,
                    responseBytes: 50
                }]
            });
        });

        it('should handle URLs with custom ports', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'http.url': 'http://localhost:3000/api/data',
                    'http.method': 'GET'
                }
            });

            processor.onEnd(span);

            const httpServiceCall = mockConnection.sendMessage.mock.calls.find(call =>
                (call[0] as any).type === 'http-service'
            );

            expect(httpServiceCall![0]).toMatchObject({
                protocol: 'http',
                host: 'localhost',
                port: 3000
            });
        });

        it('should handle error spans', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                status: { code: SpanStatusCode.ERROR, message: 'Request failed' },
                attributes: {
                    'http.url': 'https://api.example.com/error',
                    'http.method': 'GET',
                    'http.status_code': 500,
                    'exception.message': 'Network error',
                    'exception.type': 'NetworkException'
                },
                events: [{
                    name: 'exception',
                    time: [1234567890, 123456789] as [number, number],
                    attributes: {
                        'exception.message': 'Detailed error',
                        'exception.type': 'DetailedException',
                        'exception.stacktrace': 'Error at line 1'
                    }
                }]
            });

            processor.onEnd(span);

            const observationCall = mockConnection.sendMessage.mock.calls.find(call =>
                call[0].event === 'observations'
            );

            expect((observationCall![0] as any).observations[0]).toMatchObject({
                type: 'http-client',
                errorMessage: 'Detailed error',
                errorType: 'DetailedException',
                stack: 'Error at line 1'
            });
        });

        it('should handle service with namespace and environment', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                resource: resourceFromAttributes({
                    'service.name': 'user-api',
                    'service.namespace': 'production',
                    'deployment.environment': 'prod'
                }),
                attributes: {
                    'http.url': 'https://api.example.com/users',
                    'http.method': 'GET'
                }
            });

            processor.onEnd(span);

            const serviceCall = mockConnection.sendMessage.mock.calls.find(call =>
                (call[0] as any).type === 'service'
            );

            expect(serviceCall![0]).toMatchObject({
                name: 'user-api',
                namespace: 'production',
                environment: 'prod'
            });
        });

        it('should not duplicate services or interactions', () => {
            const span1 = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'http.url': 'https://api.example.com/users',
                    'http.method': 'GET'
                }
            });

            const span2 = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'http.url': 'https://api.example.com/posts',
                    'http.method': 'POST'
                }
            });

            processor.onEnd(span1);
            processor.onEnd(span2);

            // First span: service + http-service + interaction + observation + tracespan = 5
            // Second span: observation + tracespan = 2
            expect(mockConnection.sendMessage).toHaveBeenCalledTimes(7);
        });

        it('should use connection.nextSeq() for seq numbers', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'http.url': 'https://api.example.com/users',
                    'http.method': 'GET'
                }
            });

            processor.onEnd(span);

            expect(mockConnection.nextSeq).toHaveBeenCalled();
        });
    });

    describe('custom span matching', () => {
        it('should send custom observations for matching spans', () => {
            processor.updateCustomMetrics([{
                type: 'span',
                rule: { kind: 'attribute-present', key: 'custom.tag' },
                subject: 'custom-subject'
            }]);

            const span = createMockSpan({
                kind: SpanKind.INTERNAL,
                attributes: {
                    'custom.tag': 'value'
                }
            });

            processor.onEnd(span);

            const customObsCall = mockConnection.sendMessage.mock.calls.find(call =>
                call[0].event === 'observations' && call[0].observations?.[0]?.type === 'custom'
            );

            expect(customObsCall).toBeDefined();
            expect(customObsCall![0].observations[0]).toMatchObject({
                type: 'custom',
                subject: 'custom-subject',
                id: 'custom-subject',
                spanId: 'span-123',
                traceId: 'trace-123',
                attributes: { 'custom.tag': 'value' },
            });
        });

        it('should not send custom observations for non-matching spans', () => {
            processor.updateCustomMetrics([{
                type: 'span',
                rule: { kind: 'attribute-present', key: 'custom.tag' },
                subject: 'custom-subject'
            }]);

            const span = createMockSpan({
                kind: SpanKind.INTERNAL,
                attributes: {}
            });

            processor.onEnd(span);

            const customObsCall = mockConnection.sendMessage.mock.calls.find(call =>
                call[0].event === 'observations' && call[0].observations?.[0]?.type === 'custom'
            );

            expect(customObsCall).toBeUndefined();
        });
    });

    describe('matchSpanRule', () => {
        it('should match span kind', () => {
            const span = createMockSpan({ kind: SpanKind.CLIENT });
            expect(matchSpanRule(span, { kind: 'type', value: 'client' })).toBe(true);
            expect(matchSpanRule(span, { kind: 'type', value: 'server' })).toBe(false);
        });

        it('should match attribute-present', () => {
            const span = createMockSpan({ attributes: { 'foo': 'bar' } });
            expect(matchSpanRule(span, { kind: 'attribute-present', key: 'foo' })).toBe(true);
            expect(matchSpanRule(span, { kind: 'attribute-present', key: 'baz' })).toBe(false);
        });

        it('should match attribute-equals', () => {
            const span = createMockSpan({ attributes: { 'foo': 'bar' } });
            expect(matchSpanRule(span, { kind: 'attribute-equals', key: 'foo', value: 'bar' })).toBe(true);
            expect(matchSpanRule(span, { kind: 'attribute-equals', key: 'foo', value: 'baz' })).toBe(false);
        });

        it('should match all/any combinators', () => {
            const span = createMockSpan({ kind: SpanKind.CLIENT, attributes: { 'foo': 'bar' } });
            expect(matchSpanRule(span, {
                kind: 'all',
                rules: [
                    { kind: 'type', value: 'client' },
                    { kind: 'attribute-present', key: 'foo' },
                ]
            })).toBe(true);
            expect(matchSpanRule(span, {
                kind: 'any',
                rules: [
                    { kind: 'type', value: 'server' },
                    { kind: 'attribute-present', key: 'foo' },
                ]
            })).toBe(true);
        });
    });

    describe('shutdown', () => {
        it('should resolve without error', async () => {
            await expect(processor.shutdown()).resolves.toBeUndefined();
        });
    });

    describe('forceFlush', () => {
        it('should resolve without error', async () => {
            await expect(processor.forceFlush()).resolves.toBeUndefined();
        });
    });
});
