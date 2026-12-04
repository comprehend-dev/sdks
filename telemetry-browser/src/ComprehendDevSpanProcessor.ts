import {sha256} from "@noble/hashes/sha2";
import {utf8ToBytes} from "@noble/hashes/utils";
import {Context, SpanKind} from "@opentelemetry/api";
import {ReadableSpan, Span, SpanProcessor} from "@opentelemetry/sdk-trace-web";
import {
    AttributeType,
    CustomObservation,
    CustomSpanObservationSpecification,
    HttpClientObservation,
    NewObservedHttpRequestMessage,
    NewObservedHttpServiceMessage,
    NewObservedServiceMessage,
    ObservationInputMessage,
    SpanMatcherRule,
    TraceSpansMessage,
    CustomMetricSpecification,
} from "./wire-protocol";
import {WebSocketConnection} from "./WebSocketConnection";
import {toAttributeValue} from "./util";

interface ObservedService {
    name: string;
    namespace?: string;
    environment?: string;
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

export class ComprehendDevSpanProcessor implements SpanProcessor {
    private readonly connection: WebSocketConnection;
    private observedServices: ObservedService[] = [];
    private observedHttpServices: ObservedHttpService[] = [];
    private observedInteractions: Map<string, Map<string, {
        httpRequest?: ObservedHttpRequest
    }>> = new Map();
    private applicationContextSet = false;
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
        const currentService = this.discoverService(span);
        if (!currentService)
            return;

        const attrs = span.attributes;
        if (span.kind === 2) { // CLIENT span kind
            if (attrs['http.url']) {
                this.processHttpRequest(currentService, attrs['http.url'] as string, span);
            }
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
            name, namespace, environment, hash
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

        return newService;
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
                        collectedAttrs[key] = toAttributeValue(value);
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
            interactions = { httpRequest: undefined };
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
    return (span as any).parentSpanContext?.spanId ?? '';
}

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
