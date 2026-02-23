import { ExportResult, ExportResultCode } from '@opentelemetry/core';
import {
    AggregationTemporality,
    DataPointType,
    InstrumentType,
    PushMetricExporter,
    ResourceMetrics,
} from '@opentelemetry/sdk-metrics';
import { sha256 } from '@noble/hashes/sha2';
import { utf8ToBytes } from '@noble/hashes/utils';
import {
    AttributeType,
    CumulativeDataPoint,
    CustomCumulativeMetricSpecification,
    CustomMetricSpecification,
    CustomTimeSeriesMetricSpecification,
    HrTime,
    TimeSeriesDataPoint,
} from './wire-protocol';
import { WebSocketConnection } from './WebSocketConnection';

/**
 * Well-known Node.js runtime metric names that we forward as timeseries (gauge) metrics.
 * Sources:
 *  - @opentelemetry/instrumentation-runtime-node (process.runtime.nodejs.*, nodejs.*)
 *  - OTel semconv: process metrics (process.cpu.utilization, process.uptime)
 *  - OTel semconv: V8 JS metrics (v8js.memory.heap.*)
 */
const KNOWN_GAUGE_METRICS = new Set([
    // Node.js runtime instrumentation metrics (@opentelemetry/instrumentation-runtime-node)
    'process.runtime.nodejs.memory.heap.total',
    'process.runtime.nodejs.memory.heap.used',
    'process.runtime.nodejs.memory.rss',
    'process.runtime.nodejs.memory.array_buffers',
    'process.runtime.nodejs.memory.external',
    'nodejs.eventloop.delay.min',
    'nodejs.eventloop.delay.max',
    'nodejs.eventloop.delay.mean',
    'nodejs.eventloop.delay.p50',
    'nodejs.eventloop.delay.p99',
    'nodejs.eventloop.utilization',
    'nodejs.active_handles.total',
    // OTel semconv process metrics
    'process.cpu.utilization',
    'process.uptime',
    // OTel semconv V8 JS runtime metrics
    'v8js.memory.heap.limit',
    'v8js.memory.heap.used',
    'v8js.memory.heap.space.available_size',
    'v8js.memory.heap.space.physical_size',
    // Host metrics (@opentelemetry/host-metrics)
    'process.memory.usage',
]);

/** Well-known counter/cumulative metrics. */
const KNOWN_CUMULATIVE_METRICS = new Set([
    'process.cpu.time',
    'process.memory.virtual',
]);

export class ComprehendMetricsExporter implements PushMetricExporter {
    private readonly connection: WebSocketConnection;
    private customCumulativeSpecs: CustomCumulativeMetricSpecification[] = [];
    private customTimeSeriesSpecs: CustomTimeSeriesMetricSpecification[] = [];

    constructor(connection: WebSocketConnection) {
        this.connection = connection;
    }

    updateCustomMetrics(specs: CustomMetricSpecification[]): void {
        this.customCumulativeSpecs = specs.filter(
            (s): s is CustomCumulativeMetricSpecification => s.type === 'cumulative'
        );
        this.customTimeSeriesSpecs = specs.filter(
            (s): s is CustomTimeSeriesMetricSpecification => s.type === 'timeseries'
        );
    }

    export(metrics: ResourceMetrics, resultCallback: (result: ExportResult) => void): void {
        try {
            const serviceSubject = this.getServiceSubject(metrics);
            for (const scopeMetrics of metrics.scopeMetrics) {
                for (const metric of scopeMetrics.metrics) {
                    const name = metric.descriptor.name;
                    const unit = metric.descriptor.unit;

                    // Skip histogram types entirely
                    if (metric.dataPointType === DataPointType.HISTOGRAM ||
                        metric.dataPointType === DataPointType.EXPONENTIAL_HISTOGRAM) {
                        continue;
                    }

                    // Check standard well-known metrics
                    if (KNOWN_GAUGE_METRICS.has(name) && serviceSubject) {
                        this.sendTimeSeriesData(serviceSubject, name, unit, metric);
                        continue;
                    }
                    if (KNOWN_CUMULATIVE_METRICS.has(name) && serviceSubject) {
                        this.sendCumulativeData(serviceSubject, name, unit, metric);
                        continue;
                    }

                    // Check custom metric specs
                    const cumulativeSpec = this.customCumulativeSpecs.find(s => s.id === name);
                    if (cumulativeSpec) {
                        this.sendCumulativeData(cumulativeSpec.subject, name, unit, metric, cumulativeSpec.attributes);
                        continue;
                    }

                    const timeSeriesSpec = this.customTimeSeriesSpecs.find(s => s.id === name);
                    if (timeSeriesSpec) {
                        this.sendTimeSeriesData(timeSeriesSpec.subject, name, unit, metric, timeSeriesSpec.attributes);
                    }
                }
            }
            resultCallback({ code: ExportResultCode.SUCCESS });
        } catch {
            resultCallback({ code: ExportResultCode.FAILED });
        }
    }

    private sendTimeSeriesData(
        subject: string,
        name: string,
        unit: string,
        metric: { dataPointType: DataPointType, dataPoints: any[] },
        filterAttributes?: string[],
    ): void {
        const data: TimeSeriesDataPoint[] = [];
        for (const dp of metric.dataPoints) {
            data.push({
                subject,
                type: name,
                timestamp: hrTimeFromOtel(dp.endTime),
                value: dp.value as number,
                unit,
                attributes: extractAttributes(dp.attributes, filterAttributes),
            });
        }
        if (data.length > 0) {
            this.connection.sendMessage({
                event: 'timeseries',
                seq: this.connection.nextSeq(),
                data,
            });
        }
    }

    private sendCumulativeData(
        subject: string,
        name: string,
        unit: string,
        metric: { dataPointType: DataPointType, dataPoints: any[] },
        filterAttributes?: string[],
    ): void {
        const data: CumulativeDataPoint[] = [];
        for (const dp of metric.dataPoints) {
            data.push({
                subject,
                type: name,
                timestamp: hrTimeFromOtel(dp.endTime),
                value: dp.value as number,
                unit,
                attributes: extractAttributes(dp.attributes, filterAttributes),
            });
        }
        if (data.length > 0) {
            this.connection.sendMessage({
                event: 'cumulative',
                seq: this.connection.nextSeq(),
                data,
            });
        }
    }

    private getServiceSubject(metrics: ResourceMetrics): string | null {
        const attrs = metrics.resource.attributes;
        const name = attrs['service.name'] as string | undefined;
        if (!name) return null;
        const namespace = attrs['service.namespace'] as string | undefined;
        const environment = attrs['deployment.environment'] as string | undefined;
        const idString = `service:${name}:${namespace ?? ''}:${environment ?? ''}`;
        return hashIdString(idString);
    }

    selectAggregationTemporality(instrumentType: InstrumentType): AggregationTemporality {
        switch (instrumentType) {
            case InstrumentType.COUNTER:
            case InstrumentType.HISTOGRAM:
                return AggregationTemporality.DELTA;
            default:
                return AggregationTemporality.CUMULATIVE;
        }
    }

    async forceFlush(): Promise<void> {
    }

    async shutdown(): Promise<void> {
    }
}

function hashIdString(idString: string) {
    return Array.from(sha256(utf8ToBytes(idString)))
        .map(b => b.toString(16).padStart(2, '0'))
        .join('');
}

function extractAttributes(
    attrs: Record<string, any>,
    filterKeys?: string[],
): Record<string, AttributeType> {
    const result: Record<string, AttributeType> = {};
    for (const [key, value] of Object.entries(attrs)) {
        if (value === undefined) continue;
        if (filterKeys && !filterKeys.includes(key)) continue;
        result[key] = value as AttributeType;
    }
    return result;
}

/** Convert OTel HrTime to our wire protocol HrTime (same format: [seconds, nanoseconds]). */
function hrTimeFromOtel(time: [number, number]): HrTime {
    return time;
}
