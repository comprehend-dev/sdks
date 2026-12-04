export type HrTime = [number, number]; // [seconds, nanoseconds]

// As OpenTelemetry allows, minus nulls in arrays: ingestion takes an array of one kind of primitive.
export type AttributeType = string | number | boolean | string[] | number[] | boolean[];

export type ObservationInputMessage = InitMessage | StartContextMessage | EndContextMessage
                                      | NewObservedEntityMessage | NewObservedInteractionMessage
                                      | ObservationMessage | TimeSeriesMetricsMessage | CumulativeMetricsMessage
                                      | TraceSpansMessage;
export type ObservationOutputMessage = InitAck | ContextAck | CustomMetricChange | ObservedAck | ObservationsAck
                                       | TimeSeriesMetricsAck | CumulativeMetricsAck | TraceSpansAck;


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

interface BaseStartContextMessage {
    event: "context-start";
    seq: number;
    timestamp: HrTime;
    ingestionId: string;
    type: string;
}

export interface StartApplicationContext extends BaseStartContextMessage {
    type: "application";
    serviceEntityHash: string;
    correlationId: string;
    url?: string;
    attributes: {
        [key: string]: AttributeType
    };
}

export interface StartSessionContextMessage extends BaseStartContextMessage {
    type: "session";
    sessionId: string;
    attributes: {
        [key: string]: AttributeType
    };
}

export interface StartViewContextMessage extends BaseStartContextMessage {
    type: "view";
    correlationId: string;
    url: string;
    attributes: {
        [key: string]: AttributeType
    };
}

export interface StartUserFlowContextMessage extends BaseStartContextMessage {
    type: "user-flow";
    correlationId: string;
    userFlowId: string;
    attributes: {
        [key: string]: AttributeType
    };
}

export type StartContextMessage = StartApplicationContext | StartSessionContextMessage |
                                  StartViewContextMessage | StartUserFlowContextMessage;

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

export interface NewObservedHttpServiceMessage extends NewObservedEntityMessage {
    type: "http-service";
    protocol: string;
    host: string;
    port: number;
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


// Observations

export interface ObservationMessage {
    event: "observations";
    seq: number;
    observations: Array<Observation>;
}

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

export interface CustomObservation extends BaseObservation {
    type: "custom";
    id: string;
    duration?: HrTime;
    attributes: {
        [key: string]: AttributeType
    };
}

export type Observation = HttpClientObservation | CustomObservation;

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


// Custom metrics collection specification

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
