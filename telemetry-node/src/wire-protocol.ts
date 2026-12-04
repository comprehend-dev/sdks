export type HrTime = [number, number]; // [seconds, nanoseconds]

export type ObservationInputMessage = InitMessage | StartProcessContextMessage | EndContextMessage
                                      | NewObservedEntityMessage | NewObservedInteractionMessage
                                      | ObservationMessage | TimeSeriesMetricsMessage | CumulativeMetricsMessage
                                      | TraceSpansMessage | DatabaseQueryMessage;
export type ObservationOutputMessage = InitAck | ContextAck | CustomMetricChange | ObservedAck | ObservationsAck
                                       | TimeSeriesMetricsAck | CumulativeMetricsAck | TraceSpansAck
                                       | DatabaseQueryAck;


// Initialization

// Every ack other than ack-authorized may carry a warning: what of the message ingestion rejected
// and why. A rejected message is not sent again; nothing could make it pass.

export interface InitMessage {
    event: "init";
    protocolVersion: 2;
    token: string;
    // Logged by ingestion, so it can tell which SDK versions are still in use.
    sdk?: { name: string; version: string };
}

export interface InitAck {
    type: "ack-authorized";
    customMetrics: CustomMetricSpecification[];
}


// Contexts

export interface StartProcessContextMessage {
    event: "context-start";
    seq: number;
    timestamp: HrTime;
    ingestionId: string;
    type: "process";
    serviceEntityHash: string;
    resources: {
        [key: string]: AttributeType
    };
}

export interface EndContextMessage {
    event: "context-end";
    seq: number;
    timestamp: HrTime;
    ingestionId: string;
}

export interface ContextAck {
    type: "ack-context";
    seq: number;
    warning?: string;
}


// Observed entities

export interface NewObservedEntityMessage {
    event: "new-entity";
    hash: string;
    type: string;
}

export interface NewObservedServiceMessage extends NewObservedEntityMessage {
    type: "service";
    name: string;
    namespace?: string;
    environment?: string;
}

export interface NewObservedHttpRouteMessage extends NewObservedEntityMessage {
    type: "http-route";
    parent: string;
    method: string;
    route: string;
}

export interface NewObservedDatabaseMessage extends NewObservedEntityMessage {
    type: "database";
    system: string;
    name?: string;
    host?: string;
    port?: number;
}

export interface NewObservedHttpServiceMessage extends NewObservedEntityMessage {
    type: "http-service";
    protocol: string;
    host: string;
    port: number;
}

export interface NewObservedAIModelMessage extends NewObservedEntityMessage {
    type: "ai-model";
    aiSystem: string;
    aiModelName: string;
    host?: string;
}

export interface NewObservedAIAgentMessage extends NewObservedEntityMessage {
    type: "ai-agent";
    parent: string;
    agentName: string;
    agentId?: string;
    agentVersion?: string;
}

export interface NewObservedAIToolMessage extends NewObservedEntityMessage {
    type: "ai-tool";
    parent: string;
    toolName: string;
    toolType?: string;
}

export interface ObservedAck {
    type: "ack-observed";
    hash: string;
    warning?: string;
}


// Observed interactions

export interface NewObservedInteractionMessage {
    event: "new-interaction";
    hash: string;
    from: string;
    to: string;
    type: string;
}

export interface NewObservedHttpRequestMessage extends NewObservedInteractionMessage {
    type: "http-request";
}

export interface NewObservedDatabaseConnectionMessage extends NewObservedInteractionMessage {
    type: "db-connection";
    user?: string;
}

export interface NewObservedAILLMCallMessage extends NewObservedInteractionMessage {
    type: "ai-llm-call";
}

export interface NewObservedAIToolUseMessage extends NewObservedInteractionMessage {
    type: "ai-tool-use";
}

export interface NewObservedAIAgentCallMessage extends NewObservedInteractionMessage {
    type: "ai-agent-call";
}


// Observations

export interface ObservationMessage {
    event: "observations";
    seq: number;
    observations: Array<Observation>;
}

export interface AiLLMCallObservation extends BaseObservation {
    type: "ai-llm-call";
    duration: HrTime;
    aiInputTokens?: number;
    aiOutputTokens?: number;
    aiReasoningTokens?: number;
    aiCacheReadTokens?: number;
    aiCacheCreationTokens?: number;
    aiFinishReason?: string;
    aiOperation?: string;
    aiTtfcNs?: number;
    aiSystemPrompt?: string;
    aiInputMessages?: string;
    aiOutputMessages?: string;
    aiToolDefinitions?: string;
}

export interface AiAgentTurnObservation extends BaseObservation {
    type: "ai-agent-turn";
    duration: HrTime;
    aiFinishReason?: string;
}

export interface AiToolExecutionObservation extends BaseObservation {
    type: "ai-tool-execution";
    duration: HrTime;
    aiToolCallId?: string;
    aiToolCallArguments?: string;
    aiToolCallResult?: string;
}

export interface AiEvaluationObservation extends BaseObservation {
    type: "ai-evaluation";
    duration?: HrTime;
    aiEvalName: string;
    aiEvalScore?: number;
    aiEvalLabel?: string;
    aiEvalExplanation?: string;
    aiEvalModel?: string;
}

export type Observation = HttpClientObservation | HttpServerObservation | CustomObservation
    | AiLLMCallObservation | AiAgentTurnObservation | AiToolExecutionObservation | AiEvaluationObservation;

interface BaseObservation {
    subject: string;
    spanId: string;
    traceId: string;
    timestamp: HrTime;
    errorMessage?: string;
    errorType?: string;
    stack?: string;
    type: string;
}

export interface HttpClientObservation extends BaseObservation {
    type: "http-client";
    path: string;
    method: string;
    duration: HrTime;
    status?: number;
    httpVersion?: string;
    requestBytes?: number;
    responseBytes?: number;
}

export interface HttpServerObservation extends BaseObservation {
    type: "http-server";
    path: string;
    status: number;
    duration: HrTime;
    httpVersion?: string;
    requestBytes?: number;
    responseBytes?: number;
    userAgent?: string;
}

// As OpenTelemetry allows, minus nulls in arrays: ingestion takes an array of one kind of primitive.
export type AttributeType = string | number | boolean | string[] | number[] | boolean[];

export interface CustomObservation extends BaseObservation {
    type: "custom";
    id: string;
    duration?: HrTime;
    attributes: {
        [key: string]: AttributeType
    };
}

export interface ObservationsAck {
    type: "ack-observations";
    seq: number;
    warning?: string;
}


// Time series metrics

export interface TimeSeriesMetricsMessage {
    event: "timeseries";
    seq: number;
    data: TimeSeriesDataPoint[];
}

export interface TimeSeriesDataPoint {
    subject: string;
    type: string;
    timestamp: HrTime;
    value: number;
    unit: string;
    attributes: {
        [key: string]: AttributeType
    };
}

export interface TimeSeriesMetricsAck {
    type: "ack-timeseries";
    seq: number;
    warning?: string;
}


// Cumulative metrics

export interface CumulativeMetricsMessage {
    event: "cumulative";
    seq: number;
    data: CumulativeDataPoint[];
}

export interface CumulativeDataPoint {
    subject: string;
    type: string;
    timestamp: HrTime;
    value: number;
    unit: string;
    attributes: {
        [key: string]: AttributeType
    };
}

export interface CumulativeMetricsAck {
    type: "ack-cumulative";
    seq: number;
    warning?: string;
}


// Trace spans

export interface TraceSpansMessage {
    event: "tracespans";
    seq: number;
    data: TraceSpan[];
}

export interface TraceSpan {
    trace: string;
    span: string;
    parent: string;
    name: string;
    timestamp: HrTime;
}

export interface TraceSpansAck {
    type: "ack-tracespans";
    seq: number;
    warning?: string;
}


// Database query

export interface DatabaseQueryMessage {
    event: "db-query";
    seq: number;
    query: string;
    from: string;
    to: string;
    timestamp: HrTime;
    duration: HrTime;
    traceId?: string;
    spanId?: string;
    errorMessage?: string;
    errorType?: string;
    stack?: string;
    returnedRows?: number;
}

export interface DatabaseQueryAck {
    type: "ack-db-query";
    seq: number;
    warning?: string;
}


// Custom metrics

export interface CustomMetricChange {
    type: "custom-metric-change";
    customMetrics: CustomMetricSpecification[];
}

export type CustomMetricSpecification = CustomCumulativeMetricSpecification | CustomTimeSeriesMetricSpecification |
                                        CustomSpanObservationSpecification;

export interface CustomCumulativeMetricSpecification {
    type: "cumulative";
    id: string;
    attributes: string[];
    subject: string;
}

export interface CustomTimeSeriesMetricSpecification {
    type: "timeseries";
    id: string;
    attributes: string[];
    subject: string;
}

export interface CustomSpanObservationSpecification {
    type: "span";
    rule: SpanMatcherRule;
    subject: string;
}

export type SpanMatcherRule =
    | { kind: "type", value: "client" | "server" | "internal" }
    | { kind: "attribute-present", key: string }
    | { kind: "attribute-absent", key: string }
    | { kind: "attribute-equals", key: string, value: string }
    | { kind: "attribute-not-equals", key: string, value: string }
    | { kind: "all", rules: SpanMatcherRule[] }
    | { kind: "any", rules: SpanMatcherRule[] };
