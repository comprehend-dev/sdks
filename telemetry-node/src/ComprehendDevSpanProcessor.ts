import {sha256} from "@noble/hashes/sha2";
import {utf8ToBytes} from "@noble/hashes/utils";
import {Context, SpanKind} from "@opentelemetry/api";
import {ReadableSpan, Span, SpanProcessor} from "@opentelemetry/sdk-trace-base";
import {
    AttributeType,
    CustomObservation,
    CustomSpanObservationSpecification,
    DatabaseQueryMessage,
    HttpClientObservation,
    HttpServerObservation,
    NewObservedDatabaseConnectionMessage,
    NewObservedDatabaseMessage,
    NewObservedHttpRequestMessage,
    NewObservedHttpRouteMessage,
    NewObservedHttpServiceMessage,
    NewObservedServiceMessage,
    ObservationInputMessage,
    SpanMatcherRule,
    TraceSpansMessage,
    CustomMetricSpecification,
} from "./wire-protocol";
import {WebSocketConnection} from "./WebSocketConnection";

interface ObservedService {
    name: string;
    namespace?: string;
    environment?: string;
    hash: string;
    httpRoutes: ObservedHTTPRoute[];
}

interface ObservedHTTPRoute {
    method: string;
    route: string;
    hash: string;
}

interface ObservedDatabase {
    system: string;
    connection?: string;
    host?: string;
    port?: number;
    name?: string;
    hash: string;
}

interface ObservedHttpService {
    protocol: string;
    host: string;
    port?: number;
    hash: string;
}

interface ObservedHttpRequest {
    hash: string;
}

interface ObservedDatabaseConnection {
    hash: string;
    connection?: string;
    user?: string;
}

const sqlDbSystems = new Set([
    'mysql', 'postgresql', 'mssql', 'oracle', 'db2', 'sqlite', 'hsqldb', 'h2',
    'informix', 'cockroachdb', 'redshift', 'tidb', 'trino', 'greenplum', 'clickhouse'
]);

export class ComprehendDevSpanProcessor implements SpanProcessor {
    private readonly connection: WebSocketConnection;
    private observedServices: ObservedService[] = [];
    private observedDatabases: ObservedDatabase[] = [];
    private observedHttpServices: ObservedHttpService[] = [];
    private observedInteractions: Map<string, Map<string, {
        dbConnections: ObservedDatabaseConnection[],
        httpRequest?: ObservedHttpRequest
    }>> = new Map();
    private processContextSet = false;
    private spanObservationSpecs: CustomSpanObservationSpecification[] = [];

    constructor(connection: WebSocketConnection) {
        this.connection = connection;
    }

    updateCustomMetrics(specs: CustomMetricSpecification[]): void {
        this.spanObservationSpecs = specs.filter(
            (s): s is CustomSpanObservationSpecification => s.type === 'span'
        );
    }

    onStart(span: Span, parentContext: Context): void {
    }

    onEnd(span: ReadableSpan): void {
        const process = () => this.processSpan(span);
        if (span.resource.asyncAttributesPending) {
            span.resource.waitForAsyncAttributes?.().then(process);
        } else {
            process();
        }
    }

    private processSpan(span: ReadableSpan): void {
        const currentService = this.discoverService(span);
        if (!currentService)
            return;

        const attrs = span.attributes;
        if (span.kind === 1) { // Server span
            if (attrs['http.route'] && attrs['http.method']) {
                this.processHTTPRoute(currentService, attrs['http.route'] as string, attrs['http.method'] as string, span);
            }
        }
        else if (span.kind === 2) { // Client span
            if (attrs['http.url']) {
                this.processHttpRequest(currentService, attrs['http.url'] as string, span);
            }
        }
        if (attrs['db.system']) {
            this.processDatabaseOperation(currentService, span);
        }

        // Report trace span for every span
        this.reportTraceSpan(span);

        // Check custom span observation matching
        this.checkCustomSpanMatching(span);
    }

    private discoverService(span: ReadableSpan): ObservedService | undefined {
        const resAttrs = span.resource.attributes;
        const name = resAttrs['service.name'] as string | undefined;
        if (!name)
            return;
        const namespace = resAttrs['service.namespace'] as string | undefined;
        const environment = resAttrs['deployment.environment'] as string | undefined;
        const existing = this.observedServices.find(s =>
            s.name === name &&
            s.namespace === namespace &&
            s.environment === environment
        );
        if (existing)
            return existing;

        const idString = `service:${name}:${namespace ?? ''}:${environment ?? ''}`;
        const hash = hashIdString(idString);
        const newService: ObservedService = {
            name, namespace, environment, hash,
            httpRoutes: []
        };
        this.observedServices.push(newService);

        const message: NewObservedServiceMessage = {
            event: "new-entity",
            type: "service",
            hash,
            name,
            ...(namespace ? { namespace } : {}),
            ...(environment ? { environment } : {})
        };
        this.ingestMessage(message);

        // Set process context on first service discovery
        if (!this.processContextSet) {
            this.processContextSet = true;
            const resources = flattenResourceAttributes(resAttrs);
            this.connection.setProcessContext(hash, resources);
        }

        return newService;
    }

    private processHTTPRoute(service: ObservedService, route: string, method: string, span: ReadableSpan): void {
        let observedRoute = service.httpRoutes.find(r =>
            r.route === route && r.method === method
        );
        if (!observedRoute) {
            const idString = `http-route:${service.hash}:${method}:${route}`;
            const hash = hashIdString(idString);
            observedRoute = { method, route, hash };
            service.httpRoutes.push(observedRoute);

            const message: NewObservedHttpRouteMessage = {
                event: "new-entity",
                type: "http-route",
                hash,
                parent: service.hash,
                method, route
            };
            this.ingestMessage(message);
        }

        // Extract the request path, making sure we strip any query string.
        const attrs = span.attributes;
        let path: string;
        if (attrs['http.target']) {
            try {
                const rawTarget = attrs['http.target'] as string;
                const fakeUrl = new URL(rawTarget, 'http://placeholder');
                path = fakeUrl.pathname;
            } catch {
                path = '/';
            }
        }
        else if (attrs['http.url']) {
            try {
                const rawUrl = attrs['http.url'] as string;
                const parsed = new URL(rawUrl);
                path = parsed.pathname;
            } catch {
                path = '/';
            }
        }
        else {
            path = '/';
        }

        const status = attrs['http.status_code'] as number | undefined ?? 0;
        const duration = span.duration;
        const httpVersion = attrs['http.flavor'] as string | undefined;
        const userAgent = attrs['http.user_agent'] as string | undefined;
        const requestBytes = attrs['http.request_content_length'] as number | undefined;
        const responseBytes = attrs['http.response_content_length'] as number | undefined;
        const { message: errorMessage, type: errorType, stack: stack } = extractErrorInfo(span);
        const { traceId, spanId } = getSpanContext(span);
        const observation: HttpServerObservation = {
            type: 'http-server',
            subject: observedRoute.hash,
            spanId,
            traceId,
            timestamp: span.startTime,
            path,
            status,
            duration,
            ...(httpVersion ? { httpVersion } : {}),
            ...(userAgent ? { userAgent } : {}),
            ...(requestBytes !== undefined ? { requestBytes } : {}),
            ...(responseBytes !== undefined ? { responseBytes } : {}),
            ...(errorMessage ? { errorMessage } : {}),
            ...(errorType ? { errorType } : {}),
            ...(stack ? { stack } : {})
        };
        this.ingestMessage({
            event: "observations",
            seq: this.connection.nextSeq(),
            observations: [observation]
        });
    }

    private processDatabaseOperation(currentService: ObservedService, span: ReadableSpan): void {
        const attrs = span.attributes;
        const system = attrs['db.system'] as string;
        const rawConnection = attrs['db.connection_string'] as string | undefined;
        const parsed = rawConnection
            ? parseDatabaseConnectionStringRaw(rawConnection)
            : {
                scrubbed: '',
                user: undefined,
                host: (attrs['server.address'] ?? attrs['net.peer.name'] ?? attrs['net.peer.ip']) as string | undefined,
                port: (attrs['server.port'] ?? attrs['net.peer.port'] as number | undefined)?.toString(),
                name: (attrs['db.namespace'] ?? attrs['db.name']) as string | undefined,
            };

        const hash = hashIdString(`database:${system}:${parsed.host ?? ''}:${parsed.port ?? ''}:${parsed.name ?? ''}`);
        let observedDatabase = this.observedDatabases.find(db => db.hash === hash);

        if (!observedDatabase) {
            observedDatabase = {
                system,
                host: parsed.host,
                port: parsed.port ? parseInt(parsed.port) : undefined,
                name: parsed.name,
                hash
            };
            this.observedDatabases.push(observedDatabase);

            const message: NewObservedDatabaseMessage = {
                event: "new-entity",
                type: "database",
                hash,
                system,
                ...(parsed.name ? { name: parsed.name } : {}),
                ...(parsed.scrubbed ? { connection: parsed.scrubbed } : {}),
                ...(parsed.host ? { host: parsed.host } : {}),
                ...(parsed.port ? { port: parseInt(parsed.port) } : {}),
                ...(parsed.user ? { user: parsed.user } : {})
            }
            this.ingestMessage(message);
        }

        const interactions = this.getInteractions(currentService.hash, observedDatabase.hash);
        let connectionInteraction = interactions.dbConnections.find(c => c.connection === parsed.scrubbed && c.user === parsed.user);
        if (!connectionInteraction) {
            connectionInteraction = {
                hash: hashIdString(`db-connection:${currentService.hash}:${observedDatabase.hash}:${parsed.scrubbed ?? ''}:${parsed.user ?? ''}`),
                connection: parsed.scrubbed,
                user: parsed.user
            };
            interactions.dbConnections.push(connectionInteraction);
            const message: NewObservedDatabaseConnectionMessage = {
                event: "new-interaction",
                type: "db-connection",
                hash: connectionInteraction.hash,
                from: currentService.hash,
                to: observedDatabase.hash,
                ...(connectionInteraction.connection ? { connection: connectionInteraction.connection } : {}),
                ...(connectionInteraction.user ? { user: connectionInteraction.user } : {})
            };
            this.ingestMessage(message);
        }

        // For SQL databases, send raw query to server for analysis
        if (sqlDbSystems.has(system) && attrs['db.statement']) {
            const duration = span.duration;
            const returnedRows = (attrs['db.response.returned_rows'] as number | undefined)
                ?? (attrs['db.sql.rows'] as number | undefined);
            const { message: errorMessage, type: errorType, stack } = extractErrorInfo(span);
            const { traceId, spanId } = span.spanContext();
            const dbQueryMessage: DatabaseQueryMessage = {
                event: "db-query",
                seq: this.connection.nextSeq(),
                query: attrs['db.statement'] as string,
                from: currentService.hash,
                to: observedDatabase.hash,
                timestamp: span.startTime,
                duration,
                traceId,
                spanId,
                ...(errorMessage ? { errorMessage } : {}),
                ...(errorType ? { errorType } : {}),
                ...(stack ? { stack } : {}),
                ...(returnedRows !== undefined ? { returnedRows } : {})
            };
            this.ingestMessage(dbQueryMessage);
        }
    }

    private processHttpRequest(currentService: ObservedService, url: string, span: ReadableSpan): void {
        const parsed = new URL(url);
        const protocol = parsed.protocol.replace(':', '');
        const host = parsed.hostname;
        const port = parsed.port ? parseInt(parsed.port) : (protocol === 'https' ? 443 : 80);
        const idString = `http-service:${protocol}:${host}:${port}`;
        const hash = hashIdString(idString);

        let observedHttpService = this.observedHttpServices.find(s =>
            s.protocol === protocol && s.host === host && s.port === port
        );
        if (!observedHttpService) {
            observedHttpService = { protocol, host, port, hash };
            this.observedHttpServices.push(observedHttpService);

            const message: NewObservedHttpServiceMessage = {
                event: "new-entity",
                type: "http-service",
                hash,
                protocol,
                host,
                port
            };
            this.ingestMessage(message);
        }

        const interactions = this.getInteractions(currentService.hash, observedHttpService.hash);
        if (!interactions.httpRequest) {
            const idString = `http-request:${currentService.hash}:${observedHttpService.hash}`;
            const hash = hashIdString(idString);
            interactions.httpRequest = { hash };
            const message: NewObservedHttpRequestMessage = {
                event: "new-interaction",
                type: "http-request",
                hash,
                from: currentService.hash,
                to: observedHttpService.hash
            };
            this.ingestMessage(message);
        }

        const attrs = span.attributes;
        const path = parsed.pathname || '/';
        const method = span.attributes['http.method'] as string;
        if (!method)
            return;
        const status = attrs['http.status_code'] as number | undefined;
        const duration = span.duration;
        const httpVersion = span.attributes['http.flavor'] as string | undefined;
        const requestBytes = attrs['http.request_content_length'] as number | undefined;
        const responseBytes = attrs['http.response_content_length'] as number | undefined;
        const { message: errorMessage, type: errorType, stack } = extractErrorInfo(span);
        const { traceId, spanId } = getSpanContext(span);
        const observation: HttpClientObservation = {
            type: "http-client",
            subject: interactions.httpRequest.hash,
            spanId,
            traceId,
            timestamp: span.startTime,
            path,
            method,
            ...(status !== undefined ? { status } : {}),
            duration,
            ...(httpVersion !== undefined ? { httpVersion } : {}),
            ...(requestBytes !== undefined ? { requestBytes } : {}),
            ...(responseBytes !== undefined ? { responseBytes } : {}),
            ...(errorMessage ? { errorMessage } : {}),
            ...(errorType ? { errorType } : {}),
            ...(stack ? { stack } : {})
        };
        this.ingestMessage({
            event: "observations",
            seq: this.connection.nextSeq(),
            observations: [observation]
        });
    }

    private reportTraceSpan(span: ReadableSpan): void {
        const { traceId, spanId } = getSpanContext(span);
        const parent = getParentSpanId(span);
        const traceSpanMessage: TraceSpansMessage = {
            event: "tracespans",
            seq: this.connection.nextSeq(),
            data: [{
                trace: traceId,
                span: spanId,
                parent,
                name: span.name,
                timestamp: span.startTime,
            }]
        };
        this.ingestMessage(traceSpanMessage);
    }

    private checkCustomSpanMatching(span: ReadableSpan): void {
        for (const spec of this.spanObservationSpecs) {
            if (matchSpanRule(span, spec.rule)) {
                const { traceId, spanId } = getSpanContext(span);
                const { message: errorMessage, type: errorType, stack } = extractErrorInfo(span);
                const collectedAttrs: Record<string, AttributeType> = {};
                for (const [key, value] of Object.entries(span.attributes)) {
                    if (value !== undefined) {
                        collectedAttrs[key] = value as AttributeType;
                    }
                }
                const observation: CustomObservation = {
                    type: "custom",
                    subject: spec.subject,
                    id: spec.subject,
                    spanId,
                    traceId,
                    timestamp: span.startTime,
                    duration: span.duration,
                    attributes: collectedAttrs,
                    ...(errorMessage ? { errorMessage } : {}),
                    ...(errorType ? { errorType } : {}),
                    ...(stack ? { stack } : {}),
                };
                this.ingestMessage({
                    event: "observations",
                    seq: this.connection.nextSeq(),
                    observations: [observation]
                });
            }
        }
    }

    private getInteractions(from: string, to: string) {
        let fromMap = this.observedInteractions.get(from);
        if (!fromMap) {
            fromMap = new Map();
            this.observedInteractions.set(from, fromMap);
        }
        let interactions = fromMap.get(to);
        if (!interactions) {
            interactions = { httpRequest: undefined, dbConnections: [] };
            fromMap.set(to, interactions);
        }
        return interactions;
    }

    private ingestMessage(message: ObservationInputMessage) {
        this.connection.sendMessage(message);
    }

    async forceFlush(): Promise<void> {
    }

    async shutdown(): Promise<void> {
    }
}

function hashIdString(idString: string) {
    return Array.from(sha256(utf8ToBytes(idString)))
        .map(b => b.toString(16).padStart(2, '0'))
        .join('');
}

function getSpanContext(span: ReadableSpan): { traceId: string, spanId: string } {
    const ctx = span.spanContext?.();
    return {
        traceId: ctx?.traceId ?? '',
        spanId: ctx?.spanId ?? '',
    };
}

function getParentSpanId(span: ReadableSpan): string {
    return span.parentSpanContext?.spanId ?? '';
}

function flattenResourceAttributes(attrs: Record<string, any>): Record<string, AttributeType> {
    const result: Record<string, AttributeType> = {};
    function flatten(obj: any, prefix: string) {
        for (const [key, value] of Object.entries(obj)) {
            const fullKey = prefix ? `${prefix}.${key}` : key;
            if (value !== null && typeof value === 'object' && !Array.isArray(value)) {
                flatten(value, fullKey);
            } else {
                result[fullKey] = String(value);
            }
        }
    }
    flatten(attrs, '');
    return result;
}

/** Try to extract data from the database connection string. Many are URL-based; falls back to
 * semicolon-separated key=value parsing for the rest (e.g. MSSQL style). */
function parseDatabaseConnectionStringRaw(conn: string): {
    scrubbed: string;
    user?: string;
    host?: string;
    port?: string;
    name?: string;
} {
    try {
        const url = new URL(conn);
        const user = url.username || undefined;
        const host = url.hostname || undefined;
        const port = url.port || undefined;
        const dbName = url.pathname?.replace(/^\//, '') || undefined;
        url.username = '';
        url.password = '';
        return {
            scrubbed: url.toString(),
            user,
            host,
            port,
            name: dbName
        };
    } catch {
        const parts = conn.split(';');
        const kv: Record<string, string> = {};

        for (const part of parts) {
            const [k, v] = part.split('=');
            if (k && v) kv[k.trim().toLowerCase()] = v.trim();
        }

        const user = kv['user id'] || kv['uid'];
        const host = kv['server'] || kv['data source'] || kv['address'];
        const port = kv['port'];
        const name = kv['database'] || kv['initial catalog'];

        const scrubbed = Object.entries(kv)
            .filter(([key]) => !['user id', 'uid', 'password', 'pwd'].includes(key))
            .map(([k, v]) => `${k}=${v}`)
            .join(';');

        return {
            scrubbed,
            user,
            host,
            port,
            name
        };
    }
}

/** Try pretty hard to get error info out of a span, if it has any. Handles it being there as an
 * event, directly on the span with error semantics, and some other more ad-hoc cases. */
function extractErrorInfo(span: ReadableSpan): {
    message?: string;
    type?: string;
    stack?: string;
} {
    const attrs = span.attributes;

    const exceptionEvent = span.events.find(e => e.name === 'exception');
    if (exceptionEvent?.attributes) {
        const message = exceptionEvent.attributes['exception.message'] as string | undefined;
        const type = exceptionEvent.attributes['exception.type'] as string | undefined;
        const stack = exceptionEvent.attributes['exception.stacktrace'] as string | undefined;
        if (message || type || stack) {
            return { message, type, stack };
        }
    }

    const isError = span.status.code === 2;
    const message =
        (attrs['exception.message'] as string | undefined) ??
        (attrs['http.error_message'] as string | undefined) ??
        (attrs['db.response.status_code'] as string | undefined) ??
        (isError ? (attrs['otel.status_description'] as string | undefined) : undefined) ??
        (isError ? (span.status.message as string | undefined) : undefined);
    const type =
        (attrs['exception.type'] as string | undefined) ??
        (attrs['error.type'] as string | undefined) ??
        (attrs['http.error_name'] as string | undefined);
    const stack = attrs['exception.stacktrace'] as string | undefined;
    return {
        message,
        type,
        stack
    };
}

export function matchSpanRule(span: ReadableSpan, rule: SpanMatcherRule): boolean {
    switch (rule.kind) {
        case 'type': {
            const kindMap: Record<string, SpanKind> = {
                'client': SpanKind.CLIENT,
                'server': SpanKind.SERVER,
                'internal': SpanKind.INTERNAL,
            };
            return span.kind === kindMap[rule.value];
        }
        case 'attribute-present':
            return span.attributes[rule.key] !== undefined;
        case 'attribute-absent':
            return span.attributes[rule.key] === undefined;
        case 'attribute-equals':
            return String(span.attributes[rule.key]) === rule.value;
        case 'attribute-not-equals':
            return String(span.attributes[rule.key]) !== rule.value;
        case 'all':
            return rule.rules.every(r => matchSpanRule(span, r));
        case 'any':
            return rule.rules.some(r => matchSpanRule(span, r));
    }
}
