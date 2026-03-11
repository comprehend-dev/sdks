import {
    AttributeType,
    CustomMetricSpecification,
    EndContextMessage,
    InitAck,
    InitMessage,
    NewObservedEntityMessage,
    NewObservedInteractionMessage,
    ObservationInputMessage,
    ObservationOutputMessage,
    StartApplicationContext,
    StartUserFlowContextMessage,
    StartContextMessage,
    StartSessionContextMessage,
    StartViewContextMessage,
} from './wire-protocol';
import { hrTimeNow } from './util';

const INGESTION_ENDPOINT = 'wss://ingestion.comprehend.dev';

/** A queue of unacknowledged messages keyed by sequence number, with an associated ack type. */
class SeqQueue<T extends { seq: number }> {
    readonly ackType: string;
    private readonly pending = new Map<number, T>();

    constructor(ackType: string) {
        this.ackType = ackType;
    }

    add(message: T): void {
        this.pending.set(message.seq, message);
    }

    ack(seq: number): void {
        this.pending.delete(seq);
    }

    values(): IterableIterator<T> {
        return this.pending.values();
    }
}

export class WebSocketConnection {
    private readonly organization: string;
    private readonly token: string;
    private readonly logger?: (message: string) => void;
    private readonly onAuthorized?: (ack: InitAck) => void;
    private readonly onCustomMetricChange?: (specs: CustomMetricSpecification[]) => void;
    private readonly unacknowledgedObserved = new Map<string, NewObservedEntityMessage | NewObservedInteractionMessage>();

    private readonly seqQueues: Record<string, SeqQueue<any>>;
    private readonly observationsQueue = new SeqQueue<any>('ack-observations');
    private readonly timeseriesQueue = new SeqQueue<any>('ack-timeseries');
    private readonly cumulativeQueue = new SeqQueue<any>('ack-cumulative');
    private readonly traceSpansQueue = new SeqQueue<any>('ack-tracespans');
    private readonly contextQueue = new SeqQueue<StartContextMessage | EndContextMessage>('ack-context');

    private ws: WebSocket | null = null;
    private reconnectDelay = 1000;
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

        // Build a lookup from ack type to queue for dispatch in onMessage
        this.seqQueues = {};
        for (const q of [this.observationsQueue, this.timeseriesQueue, this.cumulativeQueue,
                         this.traceSpansQueue, this.contextQueue]) {
            this.seqQueues[q.ackType] = q;
        }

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
            this.scheduleReconnect();
        }
    }

    private onOpen(): void {
        this.log('WebSocket connected. Sending init/auth message.');
        this.ingestionId = crypto.randomUUID();
        const init: InitMessage = {
            event: 'init',
            protocolVersion: 2,
            token: this.token,
        };
        this.sendRaw(init);
    }

    private onMessage(event: MessageEvent): void {
        try {
            const msg: ObservationOutputMessage = JSON.parse(event.data);

            if (msg.type === 'ack-authorized') {
                this.authorized = true;
                this.log('Authorization acknowledged by server.');

                if (this.onAuthorized) {
                    this.onAuthorized(msg);
                }

                // Replay all contexts
                this.replayContexts();

                // Replay entities and interactions
                for (const message of this.unacknowledgedObserved.values()) {
                    this.sendRaw(message);
                }

                // Replay all seq-based queues
                for (const q of Object.values(this.seqQueues)) {
                    if (q === this.contextQueue) continue; // already sent above
                    for (const message of q.values()) {
                        this.sendRaw(message);
                    }
                }
            }
            else if (msg.type === 'ack-observed') {
                this.unacknowledgedObserved.delete(msg.hash);
            }
            else if (msg.type === 'custom-metric-change') {
                if (this.onCustomMetricChange) {
                    this.onCustomMetricChange(msg.customMetrics);
                }
            }
            else if ('seq' in msg) {
                // Dispatch seq-based acks to the appropriate queue
                const queue = this.seqQueues[msg.type];
                if (queue) {
                    queue.ack(msg.seq);
                }
            }
        } catch (e) {
            this.log('Error parsing message from server: ' + (e instanceof Error ? e.message : String(e)));
        }
    }

    private onClose(code: number, reason: string): void {
        this.log(`WebSocket disconnected. Code: ${code}, Reason: ${reason}`);
        this.authorized = false;
        if (this.shouldReconnect) {
            this.scheduleReconnect();
        }
    }

    private onError(): void {
        this.log('WebSocket encountered an error.');
    }

    private scheduleReconnect(): void {
        const delay = this.reconnectDelay;
        this.log(`Reconnecting in ${delay}ms...`);
        setTimeout(() => this.connect(), delay);
    }

    private sendRaw(message: ObservationInputMessage): void {
        if (this.ws && this.ws.readyState === WebSocket.OPEN) {
            this.ws.send(JSON.stringify(message));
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
            this.contextQueue.add(msg);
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
            this.contextQueue.add(msg);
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
            this.contextQueue.add(msg);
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
            this.contextQueue.add(msg);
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
            this.contextQueue.add(msg);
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
            this.contextQueue.add(msg);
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
            this.contextQueue.add(msg);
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
            this.contextQueue.add(msg);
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
        this.contextQueue.add(msg);
        this.sendRaw(msg);
    }

    public sendMessage(message: ObservationInputMessage): void {
        if (message.event === 'new-entity' || message.event === 'new-interaction') {
            this.unacknowledgedObserved.set(message.hash, message);
        }
        else if (message.event === 'observations') {
            this.observationsQueue.add(message);
        }
        else if (message.event === 'timeseries') {
            this.timeseriesQueue.add(message);
        }
        else if (message.event === 'cumulative') {
            this.cumulativeQueue.add(message);
        }
        else if (message.event === 'tracespans') {
            this.traceSpansQueue.add(message);
        }

        if (this.authorized) {
            this.sendRaw(message);
        }
    }

    public close(): void {
        this.shouldReconnect = false;
        if (this.ws) {
            this.ws.close();
        }
    }
}
