import WebSocket from 'ws';
import { randomUUID } from 'crypto';
import {
    AttributeType,
    CustomMetricSpecification,
    InitMessage,
    ObservationInputMessage,
    ObservationOutputMessage,
    StartProcessContextMessage,
    InitAck,
} from './wire-protocol';
import { hrTimeNow } from './util';
import { PendingMessages } from './PendingMessages';

const INGESTION_ENDPOINT = process.env.COMPREHEND_INGESTION_ENDPOINT || 'wss://ingestion.comprehend.dev';

// The published package always carries its package.json, one level above both src/ and dist/.
const { name: SDK_NAME, version: SDK_VERSION } = require('../package.json') as { name: string, version: string };

export const MAX_PENDING_MESSAGES = 2048;
export const MAX_PENDING_SIZE = 16 * 1024 * 1024;
// Entities and interactions are sent once per process, so one dropped here takes every observation
// about it with it. They get a store of their own that telemetry cannot push them out of; its
// bound only guards against something absurd.
export const MAX_PENDING_OBSERVED = 10_000;
export const MAX_PENDING_OBSERVED_SIZE = 4 * 1024 * 1024;

// A close after this long on an authorized connection starts the backoff over.
const STABLE_CONNECTION_MS = 30_000;

/**
 * How long to wait before reconnect attempt `attempt` (0 for the first): doubling up to a cap, and
 * half of it random, so hosts that lost the connection together do not all come back at once.
 * A refused key or init waits much longer: retrying soon cannot change the answer. Still not
 * longer than ten minutes, since a broken ingestion refuses too, and hosts should be back soon
 * after it is fixed.
 */
export function reconnectDelay(attempt: number, closeCode: number | undefined, random: () => number = Math.random): number {
    const refused = closeCode === 1008 || closeCode === 1002;
    const base = refused ? 60_000 : 1_000;
    const cap = refused ? 10 * 60_000 : 60_000;
    const delay = Math.min(cap, base * 2 ** Math.min(attempt, 20));
    return delay / 2 + random() * delay / 2;
}

// 1, 10, 100, ...: enough to notice drops, without a line per message during an outage
function isPowerOfTen(n: number): boolean {
    return Number.isInteger(Math.log10(n));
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

    private socket: WebSocket | null = null;
    private reconnectAttempt = 0;
    private authorizedAt: number | null = null;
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
            sdk: { name: SDK_NAME, version: SDK_VERSION },
        };
        this.sendRaw(init);
    }

    private onMessage(data: WebSocket.Data): void {
        try {
            const msg: ObservationOutputMessage = JSON.parse(data.toString());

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

                // Send context first if we have one
                if (this.processContext) {
                    this.sendContextStart();
                }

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
            const delay = reconnectDelay(this.reconnectAttempt++, code);
            this.log(`Reconnecting in ${Math.round(delay)} ms.`);
            setTimeout(() => this.connect(), delay);
        }
    }

    private onError(error: Error): void {
        this.log(`WebSocket encountered an error: ${error.message}`);
    }

    private sendRaw(message: ObservationInputMessage): void {
        this.sendJson(JSON.stringify(message));
    }

    private sendJson(json: string): void {
        if (this.socket && this.socket.readyState === WebSocket.OPEN) {
            this.socket.send(json);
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
        this.sendRaw(contextMsg);
    }

    public setProcessContext(serviceEntityHash: string, resources: Record<string, AttributeType>): void {
        this.processContext = { serviceEntityHash, resources };
        if (this.authorized) {
            this.sendContextStart();
        }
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
        if (this.socket) {
            this.socket.close();
        }
    }
}
