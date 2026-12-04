import {
    AttributeType,
    CustomMetricSpecification,
    EndContextMessage,
    InitAck,
    InitMessage,
    ObservationInputMessage,
    ObservationOutputMessage,
    StartApplicationContext,
    StartUserFlowContextMessage,
    StartSessionContextMessage,
    StartViewContextMessage,
} from './wire-protocol';
import { hrTimeNow } from './util';
import { PendingMessages } from './PendingMessages';

const INGESTION_ENDPOINT = 'wss://ingestion.comprehend.dev';

// Kept in step with package.json by a test; reading package.json would put all of it in the bundle.
export const SDK_NAME = '@comprehend/telemetry-browser';
export const SDK_VERSION = '0.2.4';

// Smaller than on a server: this lives in a browser tab.
export const MAX_PENDING_MESSAGES = 512;
export const MAX_PENDING_SIZE = 4 * 1024 * 1024;
// Entities and interactions are sent once per page, so one dropped here takes every observation
// about it with it. They get a store of their own that telemetry cannot push them out of; its
// bound only guards against something absurd.
export const MAX_PENDING_OBSERVED = 2_000;
export const MAX_PENDING_OBSERVED_SIZE = 1024 * 1024;

// 1, 10, 100, ...: enough to notice drops, without a line per message during an outage
function isPowerOfTen(n: number): boolean {
    return Number.isInteger(Math.log10(n));
}

// A close after this long on an authorized connection starts the backoff over.
const STABLE_CONNECTION_MS = 30_000;

/**
 * How long to wait before reconnect attempt `attempt` (0 for the first): doubling up to a cap, and
 * half of it random, so clients that lost the connection together do not all come back at once.
 * A refused key or init waits much longer: retrying soon cannot change the answer. Still not
 * longer than ten minutes, since a broken ingestion refuses too, and clients should be back soon
 * after it is fixed.
 */
export function reconnectDelay(attempt: number, closeCode: number | undefined, random: () => number = Math.random): number {
    const refused = closeCode === 1008 || closeCode === 1002;
    const base = refused ? 60_000 : 1_000;
    const cap = refused ? 10 * 60_000 : 60_000;
    const delay = Math.min(cap, base * 2 ** Math.min(attempt, 20));
    return delay / 2 + random() * delay / 2;
}

export class WebSocketConnection {
    private readonly organization: string;
    private readonly token: string;
    private readonly logger?: (message: string) => void;
    private readonly onAuthorized?: (ack: InitAck) => void;
    private readonly onCustomMetricChange?: (specs: CustomMetricSpecification[]) => void;

    // Everything sent and not acked yet, except contexts: those are started afresh on each connection.
    // Entities and interactions (keyed by hash) are replayed first, so they come before the
    // observations about them.
    private readonly pendingObserved = new PendingMessages(MAX_PENDING_OBSERVED, MAX_PENDING_OBSERVED_SIZE);
    private readonly pending = new PendingMessages(MAX_PENDING_MESSAGES, MAX_PENDING_SIZE);
    private droppedObserved = 0;
    private droppedMessages = 0;

    private ws: WebSocket | null = null;
    private reconnectAttempt = 0;
    private authorizedAt: number | null = null;
    private shouldReconnect = true;
    private authorized = false;

    private ingestionId: string = crypto.randomUUID();

    // Application context
    private applicationContext: {
        serviceEntityHash: string;
        correlationId: string;
        url?: string;
        attributes: Record<string, AttributeType>;
    } | null = null;
    private applicationIngestionId: string | null = null;

    // View context
    private viewContext: {
        correlationId: string;
        url: string;
        attributes: Record<string, AttributeType>;
    } | null = null;
    private viewIngestionId: string | null = null;

    // User flow context
    private userFlowContext: {
        correlationId: string;
        userFlowId: string;
        attributes: Record<string, AttributeType>;
    } | null = null;
    private userFlowIngestionId: string | null = null;

    // Session context
    private sessionContext: {
        sessionId: string;
        attributes: Record<string, AttributeType>;
    } | null = null;
    private sessionIngestionId: string | null = null;

    private _seq = 1;

    constructor(options: {
        organization: string,
        token: string,
        logger?: (message: string) => void,
        onAuthorized?: (ack: InitAck) => void,
        onCustomMetricChange?: (specs: CustomMetricSpecification[]) => void,
    }) {
        this.organization = options.organization;
        this.token = options.token;
        this.logger = options.logger;
        this.onAuthorized = options.onAuthorized;
        this.onCustomMetricChange = options.onCustomMetricChange;

        this.connect();
    }

    public nextSeq(): number {
        return this._seq++;
    }

    private log(message: string) {
        if (this.logger) {
            this.logger(message);
        }
    }

    private connect(): void {
        try {
            const url = `${INGESTION_ENDPOINT}/${this.organization}/observations`;
            this.log(`Attempting to connect to ${url}...`);
            this.ws = new WebSocket(url);

            this.ws.onopen = () => this.onOpen();
            this.ws.onmessage = (event) => this.onMessage(event);
            this.ws.onclose = (event) => this.onClose(event.code, event.reason);
            this.ws.onerror = () => this.onError();
        } catch (error) {
            this.log(`Failed to connect: ${error}`);
            this.scheduleReconnect(undefined);
        }
    }

    private onOpen(): void {
        this.log('WebSocket connected. Sending init/auth message.');
        this.ingestionId = crypto.randomUUID();
        const init: InitMessage = {
            event: 'init',
            protocolVersion: 2,
            token: this.token,
            sdk: { name: SDK_NAME, version: SDK_VERSION },
        };
        this.sendRaw(init);
    }

    private onMessage(event: MessageEvent): void {
        try {
            const msg: ObservationOutputMessage = JSON.parse(event.data);

            if ('warning' in msg && msg.warning) {
                this.log(`Ingestion rejected part of a message: ${msg.warning}`);
            }

            if (msg.type === 'ack-authorized') {
                this.authorized = true;
                this.authorizedAt = Date.now();
                this.log('Authorization acknowledged by server.');

                if (this.onAuthorized) {
                    this.onAuthorized(msg);
                }

                // Replay all contexts
                this.replayContexts();

                for (const json of this.pendingObserved.values()) {
                    this.sendJson(json);
                }
                for (const json of this.pending.values()) {
                    this.sendJson(json);
                }
            }
            else if (msg.type === 'ack-observed') {
                this.pendingObserved.ack(msg.hash);
            }
            else if (msg.type === 'custom-metric-change') {
                if (this.onCustomMetricChange) {
                    this.onCustomMetricChange(msg.customMetrics);
                }
            }
            else if ('seq' in msg) {
                this.pending.ack(String(msg.seq));
            }
        } catch (e) {
            this.log('Error parsing message from server: ' + (e instanceof Error ? e.message : String(e)));
        }
    }

    private onClose(code: number, reason: string): void {
        this.log(`WebSocket disconnected. Code: ${code}, Reason: ${reason}`);
        this.authorized = false;
        if (this.authorizedAt !== null && Date.now() - this.authorizedAt >= STABLE_CONNECTION_MS) {
            this.reconnectAttempt = 0;
        }
        this.authorizedAt = null;
        if (this.shouldReconnect) {
            this.scheduleReconnect(code);
        }
    }

    private onError(): void {
        this.log('WebSocket encountered an error.');
    }

    private scheduleReconnect(closeCode: number | undefined): void {
        const delay = reconnectDelay(this.reconnectAttempt++, closeCode);
        this.log(`Reconnecting in ${Math.round(delay)}ms...`);
        setTimeout(() => this.connect(), delay);
    }

    private sendRaw(message: ObservationInputMessage): void {
        this.sendJson(JSON.stringify(message));
    }

    private sendJson(json: string): void {
        if (this.ws && this.ws.readyState === WebSocket.OPEN) {
            this.ws.send(json);
        }
    }

    private replayContexts(): void {
        // Re-establish application context with new ingestion IDs
        if (this.applicationContext) {
            this.applicationIngestionId = crypto.randomUUID();
            const seq = this.nextSeq();
            const msg: StartApplicationContext = {
                event: 'context-start',
                seq,
                timestamp: hrTimeNow(),
                ingestionId: this.applicationIngestionId,
                type: 'application',
                serviceEntityHash: this.applicationContext.serviceEntityHash,
                correlationId: this.applicationContext.correlationId,
                url: this.applicationContext.url,
                attributes: this.applicationContext.attributes,
            };
            this.sendRaw(msg);
        }

        // Re-establish session context
        if (this.sessionContext) {
            this.sessionIngestionId = crypto.randomUUID();
            const seq = this.nextSeq();
            const msg: StartSessionContextMessage = {
                event: 'context-start',
                seq,
                timestamp: hrTimeNow(),
                ingestionId: this.sessionIngestionId,
                type: 'session',
                sessionId: this.sessionContext.sessionId,
                attributes: this.sessionContext.attributes,
            };
            this.sendRaw(msg);
        }

        // Re-establish view context
        if (this.viewContext) {
            this.viewIngestionId = crypto.randomUUID();
            const seq = this.nextSeq();
            const msg: StartViewContextMessage = {
                event: 'context-start',
                seq,
                timestamp: hrTimeNow(),
                ingestionId: this.viewIngestionId,
                type: 'view',
                correlationId: this.viewContext.correlationId,
                url: this.viewContext.url,
                attributes: this.viewContext.attributes,
            };
            this.sendRaw(msg);
        }

        // Re-establish user flow context
        if (this.userFlowContext) {
            this.userFlowIngestionId = crypto.randomUUID();
            const seq = this.nextSeq();
            const msg: StartUserFlowContextMessage = {
                event: 'context-start',
                seq,
                timestamp: hrTimeNow(),
                ingestionId: this.userFlowIngestionId,
                type: 'user-flow',
                correlationId: this.userFlowContext.correlationId,
                userFlowId: this.userFlowContext.userFlowId,
                attributes: this.userFlowContext.attributes,
            };
            this.sendRaw(msg);
        }
    }

    public setApplicationContext(serviceEntityHash: string, correlationId: string, url?: string, attributes: Record<string, AttributeType> = {}): void {
        this.applicationContext = { serviceEntityHash, correlationId, url, attributes };
        if (this.authorized) {
            this.applicationIngestionId = crypto.randomUUID();
            const seq = this.nextSeq();
            const msg: StartApplicationContext = {
                event: 'context-start',
                seq,
                timestamp: hrTimeNow(),
                ingestionId: this.applicationIngestionId,
                type: 'application',
                serviceEntityHash,
                correlationId,
                url,
                attributes,
            };
            this.sendRaw(msg);
        }
    }

    public setSession(sessionId: string, attributes: Record<string, AttributeType> = {}): void {
        // End previous session if any
        if (this.sessionIngestionId && this.authorized) {
            this.sendEndContext(this.sessionIngestionId);
        }
        this.sessionContext = { sessionId, attributes };
        if (this.authorized) {
            this.sessionIngestionId = crypto.randomUUID();
            const seq = this.nextSeq();
            const msg: StartSessionContextMessage = {
                event: 'context-start',
                seq,
                timestamp: hrTimeNow(),
                ingestionId: this.sessionIngestionId,
                type: 'session',
                sessionId,
                attributes,
            };
            this.sendRaw(msg);
        }
    }

    public startView(url: string, attributes: Record<string, AttributeType> = {}): void {
        // End previous view if any
        if (this.viewIngestionId && this.authorized) {
            this.sendEndContext(this.viewIngestionId);
        }
        const correlationId = crypto.randomUUID();
        this.viewContext = { correlationId, url, attributes };
        if (this.authorized) {
            this.viewIngestionId = crypto.randomUUID();
            const seq = this.nextSeq();
            const msg: StartViewContextMessage = {
                event: 'context-start',
                seq,
                timestamp: hrTimeNow(),
                ingestionId: this.viewIngestionId,
                type: 'view',
                correlationId,
                url,
                attributes,
            };
            this.sendRaw(msg);
        }
    }

    public endView(): void {
        if (this.viewIngestionId && this.authorized) {
            this.sendEndContext(this.viewIngestionId);
        }
        this.viewContext = null;
        this.viewIngestionId = null;
    }

    public startUserFlow(userFlowId: string, correlationId: string, attributes: Record<string, AttributeType> = {}): void {
        // End previous user flow if any
        if (this.userFlowIngestionId && this.authorized) {
            this.sendEndContext(this.userFlowIngestionId);
        }
        this.userFlowContext = { correlationId, userFlowId, attributes };
        if (this.authorized) {
            this.userFlowIngestionId = crypto.randomUUID();
            const seq = this.nextSeq();
            const msg: StartUserFlowContextMessage = {
                event: 'context-start',
                seq,
                timestamp: hrTimeNow(),
                ingestionId: this.userFlowIngestionId,
                type: 'user-flow',
                correlationId,
                userFlowId,
                attributes,
            };
            this.sendRaw(msg);
        }
    }

    public endUserFlow(): void {
        if (this.userFlowIngestionId && this.authorized) {
            this.sendEndContext(this.userFlowIngestionId);
        }
        this.userFlowContext = null;
        this.userFlowIngestionId = null;
    }

    public sendEndContext(ingestionId: string): void {
        const seq = this.nextSeq();
        const msg: EndContextMessage = {
            event: 'context-end',
            seq,
            timestamp: hrTimeNow(),
            ingestionId,
        };
        this.sendRaw(msg);
    }

    public sendMessage(message: ObservationInputMessage): void {
        const json = JSON.stringify(message);
        if ('hash' in message) {
            const dropped = this.pendingObserved.add(message.hash, json);
            if (dropped > 0) {
                this.droppedObserved += dropped;
                if (isPowerOfTen(this.droppedObserved)) {
                    this.log(`Dropped ${this.droppedObserved} unacknowledged entity or interaction message(s) so far: ` +
                        `more than ${MAX_PENDING_OBSERVED} messages or ${MAX_PENDING_OBSERVED_SIZE} characters were waiting.`);
                }
            }
        } else if ('seq' in message) {
            const dropped = this.pending.add(String(message.seq), json);
            if (dropped > 0) {
                this.droppedMessages += dropped;
                if (isPowerOfTen(this.droppedMessages)) {
                    this.log(`Dropped ${this.droppedMessages} unacknowledged message(s) so far: ` +
                        `more than ${MAX_PENDING_MESSAGES} messages or ${MAX_PENDING_SIZE} characters were waiting.`);
                }
            }
        }

        if (this.authorized) {
            this.sendJson(json);
        }
    }

    public close(): void {
        this.shouldReconnect = false;
        if (this.ws) {
            this.ws.close();
        }
    }
}
