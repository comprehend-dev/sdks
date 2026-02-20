import { CustomMetricSpecification, InitAck } from './wire-protocol';
import { WebSocketConnection } from './WebSocketConnection';
import { ComprehendDevSpanProcessor } from './ComprehendDevSpanProcessor';
import { ComprehendMetricsExporter } from './ComprehendMetricsExporter';

export type LogFn = (message: string) => void;

export class ComprehendSDK {
    private readonly connection: WebSocketConnection;
    private spanProcessor: ComprehendDevSpanProcessor | null = null;
    private metricsExporter: ComprehendMetricsExporter | null = null;
    private customMetricListeners: Array<(specs: CustomMetricSpecification[]) => void> = [];

    constructor(options: { organization: string, token: string, debug?: boolean | LogFn }) {
        const logger = options.debug === true ? console.log
                      : options.debug === false ? undefined
                      : options.debug;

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
    }

    private distributeCustomMetrics(specs: CustomMetricSpecification[]): void {
        for (const listener of this.customMetricListeners) {
            listener(specs);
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

    async shutdown(): Promise<void> {
        if (this.spanProcessor) {
            await this.spanProcessor.shutdown();
        }
        if (this.metricsExporter) {
            await this.metricsExporter.shutdown();
        }
        this.connection.close();
    }
}
