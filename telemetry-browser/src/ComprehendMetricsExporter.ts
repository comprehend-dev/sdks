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
import { toAttributeValue } from './util';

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
            for (const scopeMetrics of metrics.scopeMetrics) {
                for (const metric of scopeMetrics.metrics) {
                    const name = metric.descriptor.name;
                    const unit = metric.descriptor.unit;

                    // Skip histogram types entirely
                    if (metric.dataPointType === DataPointType.HISTOGRAM ||
                        metric.dataPointType === DataPointType.EXPONENTIAL_HISTOGRAM) {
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

    selectAggregationTemporality(_instrumentType: InstrumentType): AggregationTemporality {
        return AggregationTemporality.CUMULATIVE;
    }

    async forceFlush(): Promise<void> {
    }

    async shutdown(): Promise<void> {
    }
}

function extractAttributes(
    attrs: Record<string, any>,
    filterKeys?: string[],
): Record<string, AttributeType> {
    const result: Record<string, AttributeType> = {};
    for (const [key, value] of Object.entries(attrs)) {
        if (value === undefined) continue;
        if (filterKeys && !filterKeys.includes(key)) continue;
        result[key] = toAttributeValue(value);
    }
    return result;
}

/** Convert OTel HrTime to our wire protocol HrTime (same format: [seconds, nanoseconds]). */
function hrTimeFromOtel(time: [number, number]): HrTime {
    return time;
}
