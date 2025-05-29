import {HrTime} from "@opentelemetry/api";

export type ObservationInputMessage = InitMessage | NewObservedEntityMessage | NewObservedInteractionMessage | ObservationMessage;
export type ObservationOutputMessage = InitAck | ObservedAck | ObservationsAck;


export interface InitMessage {
    event: "init";
    protocolVersion: 1;
    token: string;
}


export interface NewObservedEntityMessage {
    event: "new-entity";
    type: string;
    hash: string;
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


export interface NewObservedInteractionMessage {
    event: "new-interaction";
    type: string;
    hash: string;
    from: string;
    to: string;
}

export interface NewObservedHttpRequestMessage extends NewObservedInteractionMessage {
    type: "http-request";
}

export interface NewObservedDatabaseConnectionMessage extends NewObservedInteractionMessage {
    type: "db-connection";
    connection?: string;
    user?: string;
}

export interface NewObservedDatabaseQueryMessage extends NewObservedInteractionMessage {
    type: "db-query";
    query: string;
    selects?: string[];
    inserts?: string[];
    updates?: string[];
    deletes?: string[];
}


export interface ObservationMessage {
    event: "observations";
    seq: number;
    observations: Array<Observation>;
}

export interface Observation {
    type: string;
    subject: string; // Hash of the entity or interaction the observation relates to
    timestamp: HrTime;
    errorMessage?: string;
    errorType?: string;
    stack?: string;
}

export interface HttpClientObservation extends Observation {
    type: "http-client";
    path: string;
    method: string;
    duration: HrTime;
    status?: number;
    httpVersion?: string;
    requestBytes?: number;
    responseBytes?: number;
}

export interface HttpServerObservation extends Observation {
    type: "http-server";
    path: string;
    status: number;
    duration: HrTime;
    httpVersion?: string;
    requestBytes?: number;
    responseBytes?: number;
    userAgent?: string;
}

export interface DatabaseQueryObservation extends Observation {
    type: "db-query";
    duration: HrTime;
    returnedRows?: number;
}


export interface InitAck {
    type: "ack-authorized";
}

export interface ObservedAck {
    type: "ack-observed";
    hash: string;
}

export interface ObservationsAck {
    type: "ack-observations";
    seq: number;
}
