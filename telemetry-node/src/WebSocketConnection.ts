import WebSocket from 'ws';
import {
    InitMessage,
    NewObservedEntityMessage,
    NewObservedInteractionMessage,
    ObservationInputMessage,
    ObservationMessage,
    ObservationOutputMessage,
} from './wire-protocol';

//const INGESTION_ENDPOINT = 'wss://ingestion.comprehend.dev';
const INGESTION_ENDPOINT = 'ws://localhost:9999';

export class WebSocketConnection {
    private readonly organization: string;
    private readonly token: string;
    private readonly logger?: (message: string) => void;
    private readonly unacknowledgedObserved = new Map<string, NewObservedEntityMessage | NewObservedInteractionMessage>();
    private readonly unacknowledgedObservations = new Map<number, ObservationMessage>();
    private socket: WebSocket | null = null;
    private reconnectDelay = 1000;
    private shouldReconnect = true;
    private authorized = false;

    constructor(organization: string, token: string, logger?: (message: string) => void) {
        this.organization = organization;
        this.token = token;
        this.logger = logger;
        this.connect();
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
        const init: InitMessage = {
            event: 'init',
            protocolVersion: 1,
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

                for (const message of this.unacknowledgedObserved.values()) {
                    this.sendRaw(message);
                }
                for (const message of this.unacknowledgedObservations.values()) {
                    this.sendRaw(message);
                }
            }
            else if (msg.type === 'ack-observed') {
                this.unacknowledgedObserved.delete(msg.hash);
            }
            else if (msg.type === 'ack-observations') {
                this.unacknowledgedObservations.delete(msg.seq);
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

    public sendMessage(message: ObservationInputMessage): void {
        if (message.event === 'new-entity' || message.event === 'new-interaction') {
            this.unacknowledgedObserved.set(message.hash, message);
        }
        else if (message.event === 'observations') {
            this.unacknowledgedObservations.set(message.seq, message);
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
