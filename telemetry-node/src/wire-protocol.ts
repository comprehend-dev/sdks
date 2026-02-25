export type HrTime = [number, number]; // [seconds, nanoseconds]

export type ObservationInputMessage = InitMessage | StartProcessContextMessage | EndContextMessage
                                      | NewObservedEntityMessage | NewObservedInteractionMessage
                                      | ObservationMessage | TimeSeriesMetricsMessage | CumulativeMetricsMessage
                                      | TraceSpansMessage | DatabaseQueryMessage;
export type ObservationOutputMessage = InitAck | ContextAck | CustomMetricChange | ObservedAck | ObservationsAck
                                       | TimeSeriesMetricsAck | CumulativeMetricsAck | TraceSpansAck
                                       | DatabaseQueryAck;


// Initialization

export interface InitMessage {
    event: "init";
    protocolVersion: 2;
    token: string;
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

export interface ObservedAck {
    type: "ack-observed";
    hash: string;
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
    connection?: string;
    user?: string;
}


// Observations

export interface ObservationMessage {
    event: "observations";
    seq: number;
    observations: Array<Observation>;
}

export type Observation = HttpClientObservation | HttpServerObservation | CustomObservation;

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

export type AttributeType = string | number | boolean;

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
