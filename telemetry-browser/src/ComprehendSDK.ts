import { sha256 } from '@noble/hashes/sha2';
import { utf8ToBytes } from '@noble/hashes/utils';
import { AttributeType, CustomMetricSpecification, InitAck } from './wire-protocol';
import { WebSocketConnection } from './WebSocketConnection';
import { ComprehendDevSpanProcessor } from './ComprehendDevSpanProcessor';
import { ComprehendMetricsExporter } from './ComprehendMetricsExporter';

export type LogFn = (message: string) => void;
export type ViewAttributesFn = (url: string) => Record<string, AttributeType> | Promise<Record<string, AttributeType>>;

const SESSION_STORAGE_KEY = 'comprehend-activity';

export class ComprehendSDK {
    private readonly connection: WebSocketConnection;
    private readonly serviceEntityHash: string;
    private readonly correlationId: string;
    private readonly viewAttributesFn?: ViewAttributesFn;
    private spanProcessor: ComprehendDevSpanProcessor | null = null;
    private metricsExporter: ComprehendMetricsExporter | null = null;
    private customMetricListeners: Array<(specs: CustomMetricSpecification[]) => void> = [];

    // History API hooks
    private originalPushState: typeof history.pushState | null = null;
    private originalReplaceState: typeof history.replaceState | null = null;
    private popstateHandler: (() => void) | null = null;
    private beforeUnloadHandler: (() => void) | null = null;

    // Current activity
    private currentActivityCorrelationId: string | null = null;
    private currentActivitySessionStored = false;

    constructor(options: {
        organization: string,
        token: string,
        serviceName: string,
        serviceNamespace?: string,
        environment?: string,
        debug?: boolean | LogFn,
        viewAttributes?: ViewAttributesFn,
    }) {
        const logger = options.debug === true ? console.log
                      : options.debug === false ? undefined
                      : options.debug;

        this.correlationId = crypto.randomUUID();
        this.viewAttributesFn = options.viewAttributes;

        // Compute service entity hash
        const idString = `service:${options.serviceName}:${options.serviceNamespace ?? ''}:${options.environment ?? ''}`;
        this.serviceEntityHash = hashIdString(idString);

        this.connection = new WebSocketConnection({
            organization: options.organization,
            token: options.token,
            logger,
            onAuthorized: (ack: InitAck) => {
                this.distributeCustomMetrics(ack.customMetrics);
            },
            onCustomMetricChange: (specs: CustomMetricSpecification[]) => {
                this.distributeCustomMetrics(specs);
            },
        });

        // Collect browser attributes
        const attributes: Record<string, AttributeType> = {};
        if (typeof navigator !== 'undefined') {
            if (navigator.userAgent) {
                attributes['user_agent.original'] = navigator.userAgent;
            }
            if (navigator.language) {
                attributes['browser.language'] = navigator.language;
            }
            const uaData = (navigator as any).userAgentData;
            if (uaData) {
                if (uaData.platform) {
                    attributes['browser.platform'] = uaData.platform;
                }
                if (uaData.mobile !== undefined) {
                    attributes['browser.mobile'] = uaData.mobile;
                }
                if (uaData.brands) {
                    attributes['browser.brands'] = JSON.stringify(uaData.brands);
                }
            }
        }

        // Set application context
        const url = typeof window !== 'undefined' ? window.location.href : undefined;
        this.connection.setApplicationContext(this.serviceEntityHash, this.correlationId, url, attributes);

        // Start initial view
        if (typeof window !== 'undefined') {
            this.startViewWithAttributes(window.location.href);
            this.hookHistoryApi();
        }

        // Resume persisted activity
        this.resumePersistedActivity();

        // Set up beforeunload to end contexts
        if (typeof window !== 'undefined') {
            this.beforeUnloadHandler = () => {
                this.connection.endView();
                if (this.currentActivityCorrelationId && !this.currentActivitySessionStored) {
                    this.connection.endActivity();
                }
            };
            window.addEventListener('beforeunload', this.beforeUnloadHandler);
        }
    }

    private distributeCustomMetrics(specs: CustomMetricSpecification[]): void {
        for (const listener of this.customMetricListeners) {
            listener(specs);
        }
    }

    private startViewWithAttributes(url: string): void {
        if (!this.viewAttributesFn) {
            this.connection.startView(url);
            return;
        }
        const result = this.viewAttributesFn(url);
        if (result instanceof Promise) {
            result.then(
                (attrs) => this.connection.startView(url, attrs),
                () => this.connection.startView(url),
            );
        } else {
            this.connection.startView(url, result);
        }
    }

    private hookHistoryApi(): void {
        if (typeof window === 'undefined') return;

        this.originalPushState = history.pushState.bind(history);
        this.originalReplaceState = history.replaceState.bind(history);

        const onNavigation = () => {
            this.connection.endView();
            this.startViewWithAttributes(window.location.href);
        };

        history.pushState = (...args: Parameters<typeof history.pushState>) => {
            this.originalPushState!(...args);
            onNavigation();
        };

        history.replaceState = (...args: Parameters<typeof history.replaceState>) => {
            this.originalReplaceState!(...args);
            onNavigation();
        };

        this.popstateHandler = onNavigation;
        window.addEventListener('popstate', this.popstateHandler);
    }

    private unhookHistoryApi(): void {
        if (this.originalPushState) {
            history.pushState = this.originalPushState;
            this.originalPushState = null;
        }
        if (this.originalReplaceState) {
            history.replaceState = this.originalReplaceState;
            this.originalReplaceState = null;
        }
        if (this.popstateHandler && typeof window !== 'undefined') {
            window.removeEventListener('popstate', this.popstateHandler);
            this.popstateHandler = null;
        }
    }

    private resumePersistedActivity(): void {
        if (typeof sessionStorage === 'undefined') return;
        try {
            const stored = sessionStorage.getItem(SESSION_STORAGE_KEY);
            if (stored) {
                const { correlationId, activityId } = JSON.parse(stored);
                if (correlationId && activityId) {
                    this.currentActivityCorrelationId = correlationId;
                    this.currentActivitySessionStored = true;
                    this.connection.startActivity(activityId, correlationId);
                }
            }
        } catch {
            // Ignore parse errors
        }
    }

    getSpanProcessor(): ComprehendDevSpanProcessor {
        if (!this.spanProcessor) {
            this.spanProcessor = new ComprehendDevSpanProcessor(this.connection);
            this.customMetricListeners.push((specs) => this.spanProcessor!.updateCustomMetrics(specs));
        }
        return this.spanProcessor;
    }

    getMetricsExporter(): ComprehendMetricsExporter {
        if (!this.metricsExporter) {
            this.metricsExporter = new ComprehendMetricsExporter(this.connection);
            this.customMetricListeners.push((specs) => this.metricsExporter!.updateCustomMetrics(specs));
        }
        return this.metricsExporter;
    }

    startActivity(activityId: string, attributes?: Record<string, AttributeType>, lifetime?: 'session'): void {
        // End current activity if any
        if (this.currentActivityCorrelationId) {
            this.connection.endActivity();
            if (this.currentActivitySessionStored) {
                try { sessionStorage.removeItem(SESSION_STORAGE_KEY); } catch { /* ignore */ }
            }
        }

        const correlationId = crypto.randomUUID();
        this.currentActivityCorrelationId = correlationId;
        this.currentActivitySessionStored = lifetime === 'session';

        if (lifetime === 'session') {
            try {
                sessionStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify({ correlationId, activityId }));
            } catch { /* ignore */ }
        }

        this.connection.startActivity(activityId, correlationId, attributes);
    }

    endActivity(): void {
        if (this.currentActivityCorrelationId) {
            this.connection.endActivity();
            if (this.currentActivitySessionStored) {
                try { sessionStorage.removeItem(SESSION_STORAGE_KEY); } catch { /* ignore */ }
            }
            this.currentActivityCorrelationId = null;
            this.currentActivitySessionStored = false;
        }
    }

    async shutdown(): Promise<void> {
        // End view context
        this.connection.endView();

        // End activity context
        if (this.currentActivityCorrelationId) {
            this.connection.endActivity();
            if (this.currentActivitySessionStored) {
                try { sessionStorage.removeItem(SESSION_STORAGE_KEY); } catch { /* ignore */ }
            }
            this.currentActivityCorrelationId = null;
            this.currentActivitySessionStored = false;
        }

        // Unhook history API
        this.unhookHistoryApi();

        // Remove beforeunload
        if (this.beforeUnloadHandler && typeof window !== 'undefined') {
            window.removeEventListener('beforeunload', this.beforeUnloadHandler);
            this.beforeUnloadHandler = null;
        }

        // Shutdown components
        if (this.spanProcessor) {
            await this.spanProcessor.shutdown();
        }
        if (this.metricsExporter) {
            await this.metricsExporter.shutdown();
        }
        this.connection.close();
    }
}

function hashIdString(idString: string) {
    return Array.from(sha256(utf8ToBytes(idString)))
        .map(b => b.toString(16).padStart(2, '0'))
        .join('');
}
