import WebSocket from 'ws';
import { randomUUID } from 'crypto';
import {
    AttributeType,
    CustomMetricSpecification,
    InitMessage,
    NewObservedEntityMessage,
    NewObservedInteractionMessage,
    ObservationInputMessage,
    ObservationOutputMessage,
    StartProcessContextMessage,
    InitAck,
} from './wire-protocol';
import { hrTimeNow } from './util';

const INGESTION_ENDPOINT = process.env.COMPREHEND_INGESTION_ENDPOINT || 'wss://ingestion.comprehend.dev';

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
    private readonly dbQueryQueue = new SeqQueue<any>('ack-db-query');
    private readonly contextQueue = new SeqQueue<StartProcessContextMessage>('ack-context');

    private socket: WebSocket | null = null;
    private reconnectDelay = 1000;
    private shouldReconnect = true;
    private authorized = false;

    private processContext: { serviceEntityHash: string, resources: Record<string, AttributeType> } | null = null;
    private ingestionId: string = randomUUID();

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
                         this.traceSpansQueue, this.dbQueryQueue, this.contextQueue]) {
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
        const webSocketUrl = `${INGESTION_ENDPOINT}/${this.organization}/observations`;
        this.log(`Attempting to connect to ${webSocketUrl}...`);
        this.socket = new WebSocket(webSocketUrl);

        this.socket.on('open', () => this.onOpen());
        this.socket.on('message', (data) => this.onMessage(data));
        this.socket.on('close', (code, reason) => this.onClose(code, reason.toString()));
        this.socket.on('error', (err) => this.onError(err));
    }

    private onOpen(): void {
        this.log('WebSocket connected. Sending init/auth message.');
        this.ingestionId = randomUUID();
        const init: InitMessage = {
            event: 'init',
            protocolVersion: 2,
            token: this.token,
        };
        this.sendRaw(init);
    }

    private onMessage(data: WebSocket.Data): void {
        try {
            const msg: ObservationOutputMessage = JSON.parse(data.toString());

            if (msg.type === 'ack-authorized') {
                this.authorized = true;
                this.log('Authorization acknowledged by server.');

                if (this.onAuthorized) {
                    this.onAuthorized(msg);
                }

                // Send context first if we have one
                if (this.processContext) {
                    this.sendContextStart();
                }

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
            setTimeout(() => this.connect(), this.reconnectDelay);
        }
    }

    private onError(error: Error): void {
        this.log(`WebSocket encountered an error: ${error.message}`);
    }

    private sendRaw(message: ObservationInputMessage): void {
        if (this.socket && this.socket.readyState === WebSocket.OPEN) {
            this.socket.send(JSON.stringify(message));
        }
    }

    private sendContextStart(): void {
        if (!this.processContext) return;
        const seq = this.nextSeq();
        const contextMsg: StartProcessContextMessage = {
            event: 'context-start',
            seq,
            timestamp: hrTimeNow(),
            ingestionId: this.ingestionId,
            type: 'process',
            serviceEntityHash: this.processContext.serviceEntityHash,
            resources: this.processContext.resources,
        };
        this.contextQueue.add(contextMsg);
        this.sendRaw(contextMsg);
    }

    public setProcessContext(serviceEntityHash: string, resources: Record<string, AttributeType>): void {
        this.processContext = { serviceEntityHash, resources };
        if (this.authorized) {
            this.sendContextStart();
        }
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
        else if (message.event === 'db-query') {
            this.dbQueryQueue.add(message);
        }

        if (this.authorized) {
            this.sendRaw(message);
        }
    }

    public close(): void {
        this.shouldReconnect = false;
        if (this.socket) {
            this.socket.close();
        }
    }
}
