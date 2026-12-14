import { SpanKind, SpanStatusCode } from '@opentelemetry/api';
import { ReadableSpan } from '@opentelemetry/sdk-trace-base';
import { ComprehendDevSpanProcessor, matchSpanRule } from './ComprehendDevSpanProcessor';
import { WebSocketConnection } from './WebSocketConnection';
import {
    NewObservedServiceMessage,
    NewObservedHttpRouteMessage,
    NewObservedDatabaseMessage,
    NewObservedHttpServiceMessage,
    NewObservedHttpRequestMessage,
    NewObservedDatabaseConnectionMessage,
    ObservationMessage,
    HttpServerObservation,
    HttpClientObservation,
    DatabaseQueryMessage,
    TraceSpansMessage,
    CustomObservation,
    ObservationInputMessage,
    SpanMatcherRule,
} from './wire-protocol';

// Mock the WebSocketConnection
jest.mock('./WebSocketConnection');

const MockedWebSocketConnection = WebSocketConnection as jest.MockedClass<typeof WebSocketConnection>;

describe('ComprehendDevSpanProcessor', () => {
    let processor: ComprehendDevSpanProcessor;
    let mockConnection: jest.Mocked<WebSocketConnection>;
    let sentMessages: any[];
    let seqCounter: number;

    beforeEach(() => {
        MockedWebSocketConnection.mockClear();
        sentMessages = [];
        seqCounter = 1;

        mockConnection = {
            sendMessage: jest.fn((message: any) => {
                sentMessages.push(message);
            }),
            setProcessContext: jest.fn(),
            nextSeq: jest.fn(() => seqCounter++),
            close: jest.fn()
        } as any;

        processor = new ComprehendDevSpanProcessor(mockConnection);
    });

    afterEach(() => {
        processor.shutdown();
    });

    function createMockSpan(options: {
        name?: string;
        kind?: SpanKind;
        attributes?: Record<string, any>;
        resourceAttributes?: Record<string, any>;
        status?: { code: SpanStatusCode; message?: string };
        events?: Array<{ name: string; attributes?: Record<string, any> }>;
        startTime?: [number, number];
        duration?: [number, number];
        traceId?: string;
        spanId?: string;
        parentSpanId?: string;
    } = {}): ReadableSpan {
        const {
            name = 'test-span',
            kind = SpanKind.INTERNAL,
            attributes = {},
            resourceAttributes = { 'service.name': 'test-service' },
            status = { code: SpanStatusCode.OK },
            events = [],
            startTime = [1700000000, 123456789],
            duration = [0, 100000000],
            traceId = 'abc123trace',
            spanId = 'def456span',
            parentSpanId,
        } = options;

        return {
            name,
            kind,
            attributes,
            resource: {
                attributes: resourceAttributes
            } as any,
            status,
            events: events.map(e => ({
                name: e.name,
                attributes: e.attributes || {},
                time: startTime
            })),
            startTime,
            duration,
            spanContext: () => ({ traceId, spanId, traceFlags: 1 }),
            parentSpanContext: parentSpanId ? { spanId: parentSpanId, traceId: '', traceFlags: 0 } : undefined,
        } as any;
    }

    describe('Service Discovery', () => {
        it('should register a new service and send NewObservedServiceMessage', () => {
            const span = createMockSpan({
                resourceAttributes: {
                    'service.name': 'my-api',
                    'service.namespace': 'production',
                    'deployment.environment': 'prod'
                }
            });

            processor.onEnd(span);

            const serviceMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'service');
            expect(serviceMsg).toMatchObject({
                event: 'new-entity',
                type: 'service',
                name: 'my-api',
                namespace: 'production',
                environment: 'prod'
            });
            expect(serviceMsg.hash).toBeDefined();
        });

        it('should read deployment.environment.name (the current semconv key) as the environment', () => {
            const span = createMockSpan({
                resourceAttributes: {
                    'service.name': 'my-api',
                    'service.namespace': 'production',
                    'deployment.environment.name': 'prod'
                }
            });

            processor.onEnd(span);

            const serviceMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'service');
            expect(serviceMsg).toMatchObject({
                event: 'new-entity',
                type: 'service',
                name: 'my-api',
                namespace: 'production',
                environment: 'prod'
            });
        });

        it('should prefer deployment.environment.name over the older deployment.environment when both are present', () => {
            const span = createMockSpan({
                resourceAttributes: {
                    'service.name': 'my-api',
                    'deployment.environment': 'staging', // should be ignored in favor of the modern key below
                    'deployment.environment.name': 'prod'
                }
            });

            processor.onEnd(span);

            const serviceMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'service');
            expect(serviceMsg).toMatchObject({ environment: 'prod' });
        });

        it('should not duplicate service registrations', () => {
            const span1 = createMockSpan({ resourceAttributes: { 'service.name': 'my-api' } });
            const span2 = createMockSpan({ resourceAttributes: { 'service.name': 'my-api' } });

            processor.onEnd(span1);
            processor.onEnd(span2);

            const serviceMessages = sentMessages.filter(m => m.event === 'new-entity' && m.type === 'service');
            expect(serviceMessages).toHaveLength(1);
        });

        it('should handle service without namespace and environment', () => {
            const span = createMockSpan({ resourceAttributes: { 'service.name': 'simple-service' } });

            processor.onEnd(span);

            const serviceMsg = sentMessages.find(m => m.type === 'service');
            expect(serviceMsg).toMatchObject({ name: 'simple-service' });
            expect(serviceMsg).not.toHaveProperty('namespace');
            expect(serviceMsg).not.toHaveProperty('environment');
        });

        it('should ignore spans without service.name', () => {
            const span = createMockSpan({ resourceAttributes: {} });

            processor.onEnd(span);

            expect(sentMessages).toHaveLength(0);
        });

        it('should set process context on first service discovery', () => {
            const span = createMockSpan({
                resourceAttributes: {
                    'service.name': 'my-api',
                    'deployment.environment': 'prod',
                }
            });

            processor.onEnd(span);

            expect(mockConnection.setProcessContext).toHaveBeenCalledTimes(1);
            const [hash, resources] = mockConnection.setProcessContext.mock.calls[0];
            expect(hash).toBeDefined();
            expect(resources['service.name']).toBe('my-api');
            expect(resources['deployment.environment']).toBe('prod');
        });

        it('should only set process context once', () => {
            const span1 = createMockSpan({ resourceAttributes: { 'service.name': 'svc1' } });
            const span2 = createMockSpan({ resourceAttributes: { 'service.name': 'svc2' } });

            processor.onEnd(span1);
            processor.onEnd(span2);

            expect(mockConnection.setProcessContext).toHaveBeenCalledTimes(1);
        });
    });

    describe('HTTP Route Processing', () => {
        it('should process HTTP server spans with V2 observations (spanId, traceId)', () => {
            const span = createMockSpan({
                kind: SpanKind.SERVER,
                attributes: {
                    'http.route': '/api/users/{id}',
                    'http.method': 'GET',
                    'http.target': '/api/users/123',
                    'http.status_code': 200
                },
                traceId: 'trace-abc',
                spanId: 'span-123',
            });

            processor.onEnd(span);

            const observationMessage = sentMessages.find(m => m.event === 'observations');
            const observation = observationMessage.observations[0] as HttpServerObservation;
            expect(observation).toMatchObject({
                type: 'http-server',
                path: '/api/users/123',
                status: 200,
                spanId: 'span-123',
                traceId: 'trace-abc',
            });
        });

        it('should not duplicate route registrations', () => {
            const span1 = createMockSpan({
                kind: SpanKind.SERVER,
                attributes: { 'http.route': '/api/users', 'http.method': 'GET', 'http.status_code': 200 }
            });
            const span2 = createMockSpan({
                kind: SpanKind.SERVER,
                attributes: { 'http.route': '/api/users', 'http.method': 'GET', 'http.status_code': 200 }
            });

            processor.onEnd(span1);
            processor.onEnd(span2);

            const routeMessages = sentMessages.filter(m => m.type === 'http-route');
            expect(routeMessages).toHaveLength(1);
        });
    });

    describe('HTTP Client Processing', () => {
        it('should process HTTP client spans with V2 observations', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'http.url': 'https://api.external.com/v1/data',
                    'http.method': 'GET',
                    'http.status_code': 200
                },
                traceId: 'trace-xyz',
                spanId: 'span-456',
            });

            processor.onEnd(span);

            const observationMessage = sentMessages.find(m => m.event === 'observations');
            const observation = observationMessage.observations[0] as HttpClientObservation;
            expect(observation).toMatchObject({
                type: 'http-client',
                path: '/v1/data',
                method: 'GET',
                status: 200,
                spanId: 'span-456',
                traceId: 'trace-xyz',
            });
        });

        it('new HTTP semconv — url.full + http.request.method + http.response.status_code', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'url.full': 'https://api.external.com/v2/data',
                    'http.request.method': 'POST',
                    'http.response.status_code': 201,
                    'network.protocol.version': '2',
                    'http.request.body.size': 512,
                    'http.response.body.size': 128,
                },
            });

            processor.onEnd(span);

            const obs = sentMessages.find(m => m.event === 'observations')
                ?.observations[0] as HttpClientObservation;
            expect(obs).toMatchObject({
                type: 'http-client',
                path: '/v2/data',
                method: 'POST',
                status: 201,
                httpVersion: '2',
                requestBytes: 512,
                responseBytes: 128,
            });
        });
    });

    describe('HTTP Server Processing — new semconv', () => {
        it('new HTTP semconv — http.request.method + url.path + http.response.status_code', () => {
            const span = createMockSpan({
                kind: SpanKind.SERVER,
                attributes: {
                    'http.route': '/api/items/{id}',
                    'http.request.method': 'PUT',
                    'url.path': '/api/items/42',
                    'http.response.status_code': 204,
                    'network.protocol.version': '1.1',
                    'user_agent.original': 'Mozilla/5.0',
                    'http.request.body.size': 256,
                    'http.response.body.size': 0,
                },
            });

            processor.onEnd(span);

            const obs = sentMessages.find(m => m.event === 'observations')
                ?.observations[0] as HttpServerObservation;
            expect(obs).toMatchObject({
                type: 'http-server',
                path: '/api/items/42',
                status: 204,
                httpVersion: '1.1',
                userAgent: 'Mozilla/5.0',
                requestBytes: 256,
                responseBytes: 0,
            });
        });

        it('new attributes take precedence over old when both present', () => {
            const span = createMockSpan({
                kind: SpanKind.SERVER,
                attributes: {
                    'http.route': '/api/test',
                    'http.request.method': 'GET',
                    'http.method': 'POST',              // old — should be ignored
                    'http.response.status_code': 200,
                    'http.status_code': 500,            // old — should be ignored
                    'url.path': '/api/test',
                    'network.protocol.version': '2',
                    'http.flavor': '1.1',               // old — should be ignored
                },
            });

            processor.onEnd(span);

            const routeMsg = sentMessages.find(m => m.type === 'http-route');
            expect(routeMsg?.method).toBe('GET');

            const obs = sentMessages.find(m => m.event === 'observations')
                ?.observations[0] as HttpServerObservation;
            expect(obs.status).toBe(200);
            expect(obs.httpVersion).toBe('2');
        });
    });

    describe('Database Processing', () => {
        it('should send DatabaseQueryMessage for SQL queries (server-side analysis)', () => {
            const span = createMockSpan({
                attributes: {
                    'db.system': 'postgresql',
                    'db.statement': 'SELECT * FROM users WHERE id = $1',
                    'db.name': 'myapp',
                    'net.peer.name': 'localhost',
                    'db.response.returned_rows': 1
                }
            });

            processor.onEnd(span);

            const dbQueryMsg = sentMessages.find(m => m.event === 'db-query') as DatabaseQueryMessage;
            expect(dbQueryMsg).toMatchObject({
                event: 'db-query',
                query: 'SELECT * FROM users WHERE id = $1',
                returnedRows: 1,
            });
            expect(dbQueryMsg.from).toBeDefined();
            expect(dbQueryMsg.to).toBeDefined();
            expect(dbQueryMsg.seq).toBeDefined();
        });

        it('should create database entity and connection interaction', () => {
            const span = createMockSpan({
                attributes: {
                    'db.system': 'postgresql',
                    'db.name': 'myapp',
                    'net.peer.name': 'db.example.com',
                    'net.peer.port': 5432
                }
            });

            processor.onEnd(span);

            const databaseMessage = sentMessages.find(m => m.type === 'database');
            expect(databaseMessage).toMatchObject({
                event: 'new-entity',
                type: 'database',
                system: 'postgresql',
                name: 'myapp',
                host: 'db.example.com',
                port: 5432
            });

            const connectionMessage = sentMessages.find(m => m.type === 'db-connection');
            expect(connectionMessage).toMatchObject({
                event: 'new-interaction',
                type: 'db-connection',
            });
        });

        it('takes the database from the connection string but does not send the string', () => {
            const span = createMockSpan({
                attributes: {
                    'db.system': 'postgresql',
                    'db.connection_string': 'postgresql://app:s3cret@db.internal:5432/orders',
                }
            });

            processor.onEnd(span);

            const databaseMessage = sentMessages.find(m => m.type === 'database');
            expect(databaseMessage).toMatchObject({ host: 'db.internal', port: 5432, name: 'orders' });
            expect(databaseMessage).not.toHaveProperty('connection');
            expect(databaseMessage).not.toHaveProperty('user');

            const connectionMessage = sentMessages.find(m => m.type === 'db-connection');
            expect(connectionMessage).toMatchObject({ user: 'app' });
            expect(connectionMessage).not.toHaveProperty('connection');
            expect(JSON.stringify(sentMessages)).not.toContain('s3cret');
        });

        it('should not send db-query for non-SQL database systems', () => {
            const span = createMockSpan({
                attributes: {
                    'db.system': 'mongodb',
                    'db.statement': 'db.users.find({})',
                    'db.name': 'myapp'
                }
            });

            processor.onEnd(span);

            const dbQueryMessages = sentMessages.filter(m => m.event === 'db-query');
            expect(dbQueryMessages).toHaveLength(0);
        });

        it('new DB semconv — db.system.name + db.query.text', () => {
            const span = createMockSpan({
                attributes: {
                    'db.system.name': 'postgresql',
                    'db.query.text': 'SELECT * FROM users WHERE id = $1',
                    'db.namespace': 'myapp',
                    'server.address': 'localhost',
                    'db.response.returned_rows': 1
                }
            });

            processor.onEnd(span);

            const databaseMessage = sentMessages.find(m => m.type === 'database');
            expect(databaseMessage).toMatchObject({
                type: 'database',
                system: 'postgresql',
                name: 'myapp',
            });

            const dbQueryMsg = sentMessages.find(m => m.event === 'db-query') as DatabaseQueryMessage;
            expect(dbQueryMsg).toMatchObject({
                event: 'db-query',
                query: 'SELECT * FROM users WHERE id = $1',
                returnedRows: 1,
            });
        });

        it('new attributes take precedence over old when both present', () => {
            const span = createMockSpan({
                attributes: {
                    'db.system.name': 'postgresql',
                    'db.system': 'mysql',                                          // old — should be ignored
                    'db.query.text': 'SELECT 1',
                    'db.statement': 'SELECT 2',                                     // old — should be ignored
                    'db.namespace': 'myapp',
                    'server.address': 'localhost',
                }
            });

            processor.onEnd(span);

            const databaseMessage = sentMessages.find(m => m.type === 'database');
            expect(databaseMessage?.system).toBe('postgresql');

            const dbQueryMsg = sentMessages.find(m => m.event === 'db-query') as DatabaseQueryMessage;
            expect(dbQueryMsg.query).toBe('SELECT 1');
        });

        it('gives a renamed system its older name, keeping the database identity and sending queries', () => {
            processor.onEnd(createMockSpan({
                attributes: {
                    'db.system': 'mssql',
                    'db.statement': 'SELECT 1',
                    'server.address': 'sql.example.com',
                }
            }));
            const olderDatabase = sentMessages.find(m => m.type === 'database') as NewObservedDatabaseMessage;

            sentMessages = [];
            const freshProcessor = new ComprehendDevSpanProcessor(mockConnection);
            freshProcessor.onEnd(createMockSpan({
                attributes: {
                    'db.system.name': 'microsoft.sql_server',
                    'db.query.text': 'SELECT 1',
                    'server.address': 'sql.example.com',
                }
            }));

            const database = sentMessages.find(m => m.type === 'database') as NewObservedDatabaseMessage;
            expect(database.system).toBe('mssql');
            expect(database.hash).toBe(olderDatabase.hash);
            expect(sentMessages.find(m => m.event === 'db-query')?.query).toBe('SELECT 1');
        });
    });

    describe('Trace Span Reporting', () => {
        it('should send TraceSpansMessage for every span', () => {
            const span = createMockSpan({
                name: 'GET /api/users',
                kind: SpanKind.SERVER,
                attributes: {
                    'http.route': '/api/users',
                    'http.method': 'GET',
                    'http.status_code': 200,
                },
                traceId: 'trace-001',
                spanId: 'span-001',
                parentSpanId: 'span-000',
            });

            processor.onEnd(span);

            const traceSpanMsg = sentMessages.find(m => m.event === 'tracespans') as TraceSpansMessage;
            expect(traceSpanMsg).toBeDefined();
            expect(traceSpanMsg.data).toHaveLength(1);
            expect(traceSpanMsg.data[0]).toMatchObject({
                trace: 'trace-001',
                span: 'span-001',
                parent: 'span-000',
                name: 'GET /api/users',
            });
        });

        it('should use empty string for parent when no parentSpanId', () => {
            const span = createMockSpan({
                traceId: 'trace-root',
                spanId: 'span-root',
                // no parentSpanId
            });

            processor.onEnd(span);

            const traceSpanMsg = sentMessages.find(m => m.event === 'tracespans') as TraceSpansMessage;
            expect(traceSpanMsg.data[0].parent).toBe('');
        });

        it('should send trace span even for internal spans with no http/db attributes', () => {
            const span = createMockSpan({
                name: 'internal-operation',
                kind: SpanKind.INTERNAL,
            });

            processor.onEnd(span);

            const traceSpanMsg = sentMessages.find(m => m.event === 'tracespans');
            expect(traceSpanMsg).toBeDefined();
        });
    });

    describe('Custom Span Observation Matching', () => {
        it('should match spans by type rule', () => {
            processor.updateCustomMetrics([{
                type: 'span',
                rule: { kind: 'type', value: 'server' },
                subject: 'custom-server-obs',
            }]);

            const span = createMockSpan({
                kind: SpanKind.SERVER,
                attributes: {
                    'http.route': '/test',
                    'http.method': 'GET',
                    'http.status_code': 200,
                },
            });

            processor.onEnd(span);

            const customObs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap((m: ObservationMessage) => m.observations)
                .find((o: any) => o.type === 'custom') as CustomObservation;

            expect(customObs).toBeDefined();
            expect(customObs.subject).toBe('custom-server-obs');
            expect(customObs.id).toBe('custom-server-obs');
            expect(customObs.duration).toBeDefined();
            expect(customObs.attributes).toBeDefined();
        });

        it('should match spans by attribute-present rule', () => {
            processor.updateCustomMetrics([{
                type: 'span',
                rule: { kind: 'attribute-present', key: 'custom.attr' },
                subject: 'has-custom-attr',
            }]);

            const spanWith = createMockSpan({ attributes: { 'custom.attr': 'value' } });
            const spanWithout = createMockSpan({ attributes: {} });

            processor.onEnd(spanWith);
            processor.onEnd(spanWithout);

            const customObs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap((m: ObservationMessage) => m.observations)
                .filter((o: any) => o.type === 'custom');

            expect(customObs).toHaveLength(1);
        });

        it('should match spans by compound all rule', () => {
            processor.updateCustomMetrics([{
                type: 'span',
                rule: {
                    kind: 'all',
                    rules: [
                        { kind: 'type', value: 'client' },
                        { kind: 'attribute-equals', key: 'rpc.system', value: 'grpc' },
                    ]
                },
                subject: 'grpc-client',
            }]);

            const matchingSpan = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: { 'rpc.system': 'grpc', 'http.url': 'http://x' },
            });
            const nonMatchingSpan = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: { 'rpc.system': 'thrift' },
            });

            processor.onEnd(matchingSpan);
            processor.onEnd(nonMatchingSpan);

            const customObs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap((m: ObservationMessage) => m.observations)
                .filter((o: any) => o.type === 'custom');

            expect(customObs).toHaveLength(1);
            expect(customObs[0].subject).toBe('grpc-client');
        });

        it('should not create custom observations when no specs match', () => {
            processor.updateCustomMetrics([{
                type: 'span',
                rule: { kind: 'type', value: 'internal' },
                subject: 'internal-only',
            }]);

            const span = createMockSpan({ kind: SpanKind.SERVER });
            processor.onEnd(span);

            const customObs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap((m: ObservationMessage) => m.observations)
                .filter((o: any) => o.type === 'custom');

            expect(customObs).toHaveLength(0);
        });
    });

    describe('Error Handling', () => {
        it('should extract error information from exception events', () => {
            const span = createMockSpan({
                kind: SpanKind.SERVER,
                attributes: {
                    'http.route': '/api/error',
                    'http.method': 'GET',
                    'http.status_code': 500
                },
                events: [{
                    name: 'exception',
                    attributes: {
                        'exception.message': 'Database connection failed',
                        'exception.type': 'ConnectionError',
                        'exception.stacktrace': 'Error at line 42\n  at method()'
                    }
                }],
                status: { code: SpanStatusCode.ERROR, message: 'Internal server error' }
            });

            processor.onEnd(span);

            const observationMessage = sentMessages.find(m => m.event === 'observations');
            const observation = observationMessage.observations[0];
            expect(observation).toMatchObject({
                errorMessage: 'Database connection failed',
                errorType: 'ConnectionError',
                stack: 'Error at line 42\n  at method()'
            });
        });
    });

    describe('Sequence Numbers', () => {
        it('should use connection.nextSeq() for observation messages', () => {
            const span1 = createMockSpan({
                kind: SpanKind.SERVER,
                attributes: { 'http.route': '/api/test1', 'http.method': 'GET', 'http.status_code': 200 }
            });
            const span2 = createMockSpan({
                kind: SpanKind.SERVER,
                attributes: { 'http.route': '/api/test2', 'http.method': 'GET', 'http.status_code': 200 }
            });

            processor.onEnd(span1);
            processor.onEnd(span2);

            // nextSeq is called for observations AND tracespans
            expect(mockConnection.nextSeq).toHaveBeenCalled();

            const observationMessages = sentMessages.filter(m => m.event === 'observations');
            // Each should have a unique seq
            const seqs = observationMessages.map((m: any) => m.seq);
            expect(new Set(seqs).size).toBe(seqs.length);
        });
    });

    describe('Processor Lifecycle', () => {
        it('should handle forceFlush without error', async () => {
            await expect(processor.forceFlush()).resolves.toBeUndefined();
        });

        it('onStart tracks the span ID', () => {
            expect(() => processor.onStart(
                { spanContext: () => ({ spanId: 'test-span-id' }) } as any,
                {} as any
            )).not.toThrow();
        });
    });

    describe('AI span processing', () => {
        it('ai-model entity discovery — CLIENT chat span emits ai-model entity, ai-llm-call interaction, and observation', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'gen_ai.operation.name': 'chat',
                    'gen_ai.provider.name': 'anthropic',
                    'gen_ai.request.model': 'claude-haiku-4.5',
                    'server.address': 'openrouter.ai',
                    'gen_ai.usage.input_tokens': 100,
                    'gen_ai.usage.output_tokens': 50,
                },
            });

            processor.onEnd(span);

            // Should emit a new-entity of type ai-model
            const modelMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'ai-model');
            expect(modelMsg).toMatchObject({
                event: 'new-entity',
                type: 'ai-model',
                aiSystem: 'anthropic',
                aiModelName: 'claude-haiku-4.5',
                host: 'openrouter.ai',
            });
            expect(modelMsg.hash).toBeDefined();

            // Should emit a new-interaction of type ai-llm-call from service to model
            const interactionMsg = sentMessages.find(m => m.event === 'new-interaction' && m.type === 'ai-llm-call');
            expect(interactionMsg).toMatchObject({
                event: 'new-interaction',
                type: 'ai-llm-call',
            });
            expect(interactionMsg.from).toBeDefined();
            expect(interactionMsg.to).toBe(modelMsg.hash);
            expect(interactionMsg.hash).toBeDefined();

            // Should emit an observations message of type ai-llm-call carrying token counts
            const obsMsg = sentMessages.find(m => m.event === 'observations');
            expect(obsMsg).toBeDefined();
            const obs = obsMsg.observations.find((o: any) => o.type === 'ai-llm-call');
            expect(obs).toMatchObject({
                type: 'ai-llm-call',
                aiInputTokens: 100,
                aiOutputTokens: 50,
            });
            expect(obs.subject).toBe(interactionMsg.hash);
        });

        it('ai-agent entity + turn observation — INTERNAL invoke_agent span emits ai-agent entity and ai-agent-turn observation', () => {
            const span = createMockSpan({
                kind: SpanKind.INTERNAL,
                attributes: {
                    'gen_ai.operation.name': 'invoke_agent',
                    'gen_ai.agent.name': 'reynard',
                },
            });

            processor.onEnd(span);

            // Should emit a new-entity of type ai-agent
            const agentMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'ai-agent');
            expect(agentMsg).toMatchObject({
                event: 'new-entity',
                type: 'ai-agent',
                agentName: 'reynard',
            });
            expect(agentMsg.hash).toBeDefined();
            expect(agentMsg.parent).toBeDefined();

            // Should emit an observations message of type ai-agent-turn
            const obsMsg = sentMessages.find(m => m.event === 'observations');
            expect(obsMsg).toBeDefined();
            const obs = obsMsg.observations.find((o: any) => o.type === 'ai-agent-turn');
            expect(obs).toMatchObject({
                type: 'ai-agent-turn',
                subject: agentMsg.hash,
            });
        });

        it('agent attribution for LLM calls — LLM call is deferred until parent agent span ends, then from=agent-hash', () => {
            // Start the agent span so it's tracked as active
            processor.onStart(
                { spanContext: () => ({ spanId: 'agent-span' }) } as any,
                {} as any
            );

            // End the LLM call (child of agent span) — should be deferred
            const llmSpan = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'gen_ai.operation.name': 'chat',
                    'gen_ai.provider.name': 'anthropic',
                    'gen_ai.request.model': 'claude-haiku-4.5',
                },
                parentSpanId: 'agent-span',
                spanId: 'llm-span',
            });
            processor.onEnd(llmSpan);

            // At this point, the agent span hasn't ended yet — no ai-llm-call interaction or observation yet
            const prematureInteraction = sentMessages.find(m => m.event === 'new-interaction' && m.type === 'ai-llm-call');
            expect(prematureInteraction).toBeUndefined();
            const prematureObs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-llm-call');
            expect(prematureObs).toBeUndefined();

            // Now end the agent span — this should flush the deferred LLM call
            const agentSpan = createMockSpan({
                kind: SpanKind.INTERNAL,
                attributes: {
                    'gen_ai.operation.name': 'invoke_agent',
                    'gen_ai.agent.name': 'reynard',
                },
                spanId: 'agent-span',
            });
            processor.onEnd(agentSpan);

            // Now the ai-llm-call interaction should have been emitted
            const interactionMsg = sentMessages.find(m => m.event === 'new-interaction' && m.type === 'ai-llm-call');
            expect(interactionMsg).toBeDefined();

            // The ai-agent entity should have been emitted
            const agentMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'ai-agent');
            expect(agentMsg).toBeDefined();

            // The from hash of the ai-llm-call should be the agent's hash, not the service hash
            const serviceMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'service');
            expect(interactionMsg.from).toBe(agentMsg.hash);
            expect(interactionMsg.from).not.toBe(serviceMsg.hash);

            // And the observation should exist
            const obs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-llm-call');
            expect(obs).toBeDefined();
            expect(obs.subject).toBe(interactionMsg.hash);
        });

        it('ai-tool entity + execution observation with agent attribution — tool deferred until agent ends', () => {
            // Start the agent span so it's tracked as active
            processor.onStart(
                { spanContext: () => ({ spanId: 'agent-span-2' }) } as any,
                {} as any
            );

            // End the tool span (child of agent span) — should be deferred
            const toolSpan = createMockSpan({
                kind: SpanKind.INTERNAL,
                attributes: {
                    'gen_ai.operation.name': 'execute_tool',
                    'gen_ai.tool.name': 'read_file',
                },
                parentSpanId: 'agent-span-2',
                spanId: 'tool-span',
            });
            processor.onEnd(toolSpan);

            // Tool entity and interaction should not be emitted yet
            expect(sentMessages.find(m => m.event === 'new-entity' && m.type === 'ai-tool')).toBeUndefined();
            expect(sentMessages.find(m => m.event === 'new-interaction' && m.type === 'ai-tool-use')).toBeUndefined();
            const prematureObs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-tool-execution');
            expect(prematureObs).toBeUndefined();

            // End the agent span — this flushes the deferred tool processing
            const agentSpan = createMockSpan({
                kind: SpanKind.INTERNAL,
                attributes: {
                    'gen_ai.operation.name': 'invoke_agent',
                    'gen_ai.agent.name': 'reynard',
                },
                spanId: 'agent-span-2',
            });
            processor.onEnd(agentSpan);

            const agentMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'ai-agent');
            expect(agentMsg).toBeDefined();

            // ai-tool entity should use parent=agent-hash
            const toolMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'ai-tool');
            expect(toolMsg).toMatchObject({
                event: 'new-entity',
                type: 'ai-tool',
                toolName: 'read_file',
                parent: agentMsg.hash,
            });
            expect(toolMsg.hash).toBeDefined();

            // ai-tool-use interaction should be from agent
            const toolUseMsg = sentMessages.find(m => m.event === 'new-interaction' && m.type === 'ai-tool-use');
            expect(toolUseMsg).toMatchObject({
                event: 'new-interaction',
                type: 'ai-tool-use',
                from: agentMsg.hash,
                to: toolMsg.hash,
            });

            // ai-tool-execution observation should exist
            const obs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-tool-execution');
            expect(obs).toMatchObject({
                type: 'ai-tool-execution',
                subject: toolUseMsg.hash,
            });
        });

        it('tool call id/arguments/result — forwarded from gen_ai.tool.call.* span attributes onto the observation', () => {
            const toolSpan = createMockSpan({
                kind: SpanKind.INTERNAL,
                attributes: {
                    'gen_ai.operation.name': 'execute_tool',
                    'gen_ai.tool.name': 'read_file',
                    'gen_ai.tool.call.id': 'call_abc123',
                    'gen_ai.tool.call.arguments': '{"path":"/tmp/foo.txt"}',
                    'gen_ai.tool.call.result': '{"content":"hello"}',
                },
                spanId: 'tool-span-args',
            });
            processor.onEnd(toolSpan);

            const obs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-tool-execution');
            expect(obs).toMatchObject({
                type: 'ai-tool-execution',
                aiToolCallId: 'call_abc123',
                aiToolCallArguments: '{"path":"/tmp/foo.txt"}',
                aiToolCallResult: '{"content":"hello"}',
            });
        });

        it('tool call id/arguments/result — omitted from the observation when absent on the span', () => {
            const toolSpan = createMockSpan({
                kind: SpanKind.INTERNAL,
                attributes: {
                    'gen_ai.operation.name': 'execute_tool',
                    'gen_ai.tool.name': 'read_file',
                },
                spanId: 'tool-span-no-args',
            });
            processor.onEnd(toolSpan);

            const obs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-tool-execution');
            expect(obs).toBeDefined();
            expect(obs.aiToolCallId).toBeUndefined();
            expect(obs.aiToolCallArguments).toBeUndefined();
            expect(obs.aiToolCallResult).toBeUndefined();
        });

        it('token counts on LLM call — all token fields and TTFC are mapped correctly', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'gen_ai.operation.name': 'chat',
                    'gen_ai.provider.name': 'anthropic',
                    'gen_ai.request.model': 'claude-sonnet-4-5',
                    'gen_ai.usage.input_tokens': 1000,
                    'gen_ai.usage.output_tokens': 200,
                    'gen_ai.usage.cache_read.input_tokens': 800,
                    'gen_ai.usage.cache_creation.input_tokens': 300,
                    'gen_ai.usage.reasoning.output_tokens': 50,
                    'gen_ai.response.time_to_first_chunk': 1.234,
                },
            });

            processor.onEnd(span);

            const obs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-llm-call');

            expect(obs).toMatchObject({
                type: 'ai-llm-call',
                aiInputTokens: 1000,
                aiOutputTokens: 200,
                aiCacheReadTokens: 800,
                aiCacheCreationTokens: 300,
                aiReasoningTokens: 50,
                // 1.234 seconds * 1_000_000_000, rounded to integer nanoseconds
                aiTtfcNs: 1_234_000_000,
            });
        });

        it('finish reason — first element of gen_ai.response.finish_reasons becomes aiFinishReason', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'gen_ai.operation.name': 'chat',
                    'gen_ai.provider.name': 'anthropic',
                    'gen_ai.request.model': 'claude-haiku-4.5',
                    'gen_ai.response.finish_reasons': ['end_turn', 'stop'],
                },
            });

            processor.onEnd(span);

            const obs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-llm-call');

            expect(obs).toMatchObject({
                type: 'ai-llm-call',
                aiFinishReason: 'end_turn',
            });
        });

        it('older OTel semconv — gen_ai.system identifies provider when gen_ai.provider.name absent', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'gen_ai.operation.name': 'chat',
                    'gen_ai.system': 'anthropic',  // older attribute name
                    'gen_ai.request.model': 'claude-3-haiku',
                },
            });

            processor.onEnd(span);

            const modelMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'ai-model');
            expect(modelMsg).toBeDefined();
            expect(modelMsg.aiSystem).toBe('anthropic');
        });

        it('older OTel semconv — prompt_tokens and completion_tokens map to input/output tokens', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'gen_ai.operation.name': 'chat',
                    'gen_ai.provider.name': 'openai',
                    'gen_ai.request.model': 'gpt-4o',
                    'gen_ai.usage.prompt_tokens': 800,
                    'gen_ai.usage.completion_tokens': 150,
                },
            });

            processor.onEnd(span);

            const obs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-llm-call');
            expect(obs).toMatchObject({
                aiInputTokens: 800,
                aiOutputTokens: 150,
            });
        });

        it('new token attribute names take precedence over old when both present', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'gen_ai.operation.name': 'chat',
                    'gen_ai.provider.name': 'openai',
                    'gen_ai.request.model': 'gpt-4o',
                    'gen_ai.usage.input_tokens': 1000,
                    'gen_ai.usage.prompt_tokens': 800,   // old — should be ignored
                    'gen_ai.usage.output_tokens': 200,
                    'gen_ai.usage.completion_tokens': 150, // old — should be ignored
                },
            });

            processor.onEnd(span);

            const obs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-llm-call');
            expect(obs).toMatchObject({
                aiInputTokens: 1000,
                aiOutputTokens: 200,
            });
        });

        it('no agent context — CLIENT chat span with no parent emits immediately with from=service hash', () => {
            const span = createMockSpan({
                kind: SpanKind.CLIENT,
                attributes: {
                    'gen_ai.operation.name': 'chat',
                    'gen_ai.provider.name': 'openai',
                    'gen_ai.request.model': 'gpt-4o',
                },
                // No parentSpanId
            });

            processor.onEnd(span);

            const serviceMsg = sentMessages.find(m => m.event === 'new-entity' && m.type === 'service');
            const interactionMsg = sentMessages.find(m => m.event === 'new-interaction' && m.type === 'ai-llm-call');

            expect(interactionMsg).toBeDefined();
            // from should be the service hash
            expect(interactionMsg.from).toBe(serviceMsg.hash);

            // Observation should be emitted immediately (not deferred)
            const obs = sentMessages
                .filter(m => m.event === 'observations')
                .flatMap(m => m.observations)
                .find((o: any) => o.type === 'ai-llm-call');
            expect(obs).toBeDefined();
        });
    });
});

describe('matchSpanRule', () => {
    function createSpan(kind: SpanKind, attributes: Record<string, any> = {}): ReadableSpan {
        return {
            kind,
            attributes,
            name: 'test',
            spanContext: () => ({ traceId: '', spanId: '', traceFlags: 0 }),
        } as any;
    }

    it('should match type rule', () => {
        expect(matchSpanRule(createSpan(SpanKind.SERVER), { kind: 'type', value: 'server' })).toBe(true);
        expect(matchSpanRule(createSpan(SpanKind.CLIENT), { kind: 'type', value: 'server' })).toBe(false);
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL), { kind: 'type', value: 'internal' })).toBe(true);
    });

    it('should match attribute-present rule', () => {
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL, { 'foo': 'bar' }), { kind: 'attribute-present', key: 'foo' })).toBe(true);
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL, {}), { kind: 'attribute-present', key: 'foo' })).toBe(false);
    });

    it('should match attribute-absent rule', () => {
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL, {}), { kind: 'attribute-absent', key: 'foo' })).toBe(true);
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL, { 'foo': 'bar' }), { kind: 'attribute-absent', key: 'foo' })).toBe(false);
    });

    it('should match attribute-equals rule', () => {
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL, { 'k': 'v' }), { kind: 'attribute-equals', key: 'k', value: 'v' })).toBe(true);
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL, { 'k': 'other' }), { kind: 'attribute-equals', key: 'k', value: 'v' })).toBe(false);
    });

    it('should match attribute-not-equals rule', () => {
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL, { 'k': 'other' }), { kind: 'attribute-not-equals', key: 'k', value: 'v' })).toBe(true);
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL, { 'k': 'v' }), { kind: 'attribute-not-equals', key: 'k', value: 'v' })).toBe(false);
    });

    it('should match all rule', () => {
        const rule: SpanMatcherRule = {
            kind: 'all',
            rules: [
                { kind: 'type', value: 'server' },
                { kind: 'attribute-present', key: 'http.route' },
            ]
        };
        expect(matchSpanRule(createSpan(SpanKind.SERVER, { 'http.route': '/api' }), rule)).toBe(true);
        expect(matchSpanRule(createSpan(SpanKind.SERVER, {}), rule)).toBe(false);
        expect(matchSpanRule(createSpan(SpanKind.CLIENT, { 'http.route': '/api' }), rule)).toBe(false);
    });

    it('should match any rule', () => {
        const rule: SpanMatcherRule = {
            kind: 'any',
            rules: [
                { kind: 'type', value: 'server' },
                { kind: 'type', value: 'client' },
            ]
        };
        expect(matchSpanRule(createSpan(SpanKind.SERVER), rule)).toBe(true);
        expect(matchSpanRule(createSpan(SpanKind.CLIENT), rule)).toBe(true);
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL), rule)).toBe(false);
    });

    it('should handle nested rules', () => {
        const rule: SpanMatcherRule = {
            kind: 'all',
            rules: [
                { kind: 'any', rules: [
                    { kind: 'type', value: 'server' },
                    { kind: 'type', value: 'client' },
                ]},
                { kind: 'attribute-equals', key: 'rpc.system', value: 'grpc' },
            ]
        };
        expect(matchSpanRule(createSpan(SpanKind.SERVER, { 'rpc.system': 'grpc' }), rule)).toBe(true);
        expect(matchSpanRule(createSpan(SpanKind.INTERNAL, { 'rpc.system': 'grpc' }), rule)).toBe(false);
    });
});
