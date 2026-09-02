import { ExportResultCode } from '@opentelemetry/core';
import {
    AggregationTemporality,
    DataPointType,
    InstrumentType,
    ResourceMetrics,
} from '@opentelemetry/sdk-metrics';
import { ComprehendMetricsExporter } from './ComprehendMetricsExporter';
import { WebSocketConnection } from './WebSocketConnection';
import {
    CumulativeMetricsMessage,
    TimeSeriesMetricsMessage,
    CustomMetricSpecification,
} from './wire-protocol';

jest.mock('./WebSocketConnection');

describe('ComprehendMetricsExporter', () => {
    let exporter: ComprehendMetricsExporter;
    let mockConnection: jest.Mocked<WebSocketConnection>;
    let sentMessages: any[];
    let seqCounter: number;

    beforeEach(() => {
        sentMessages = [];
        seqCounter = 1;

        mockConnection = {
            sendMessage: jest.fn((message: any) => {
                sentMessages.push(message);
            }),
            nextSeq: jest.fn(() => seqCounter++),
            close: jest.fn(),
            setProcessContext: jest.fn(),
        } as any;

        exporter = new ComprehendMetricsExporter(mockConnection);
    });

    function createResourceMetrics(metrics: Array<{
        name: string;
        unit?: string;
        dataPointType: DataPointType;
        dataPoints: Array<{
            startTime?: [number, number];
            endTime: [number, number];
            attributes: Record<string, any>;
            value: any;
        }>;
        isMonotonic?: boolean;
    }>, resourceAttributes: Record<string, any> = { 'service.name': 'test-service' }): ResourceMetrics {
        return ({
            resource: { attributes: resourceAttributes } as any,
            scopeMetrics: [{
                scope: { name: 'test-scope' } as any,
                metrics: metrics.map(m => ({
                    descriptor: {
                        name: m.name,
                        description: '',
                        unit: m.unit ?? '',
                        valueType: 0,
                    },
                    dataPointType: m.dataPointType,
                    dataPoints: m.dataPoints.map(dp => ({
                        startTime: dp.startTime ?? [0, 0],
                        endTime: dp.endTime,
                        attributes: dp.attributes,
                        value: dp.value,
                    })),
                    ...(m.isMonotonic !== undefined ? { isMonotonic: m.isMonotonic } : {}),
                    aggregationTemporality: AggregationTemporality.CUMULATIVE,
                })),
            }],
        }) as ResourceMetrics;
    }

    describe('Standard Gauge Metrics', () => {
        it('should forward known gauge metrics as timeseries', () => {
            const rm = createResourceMetrics([{
                name: 'process.runtime.nodejs.memory.heap.used',
                unit: 'By',
                dataPointType: DataPointType.GAUGE,
                dataPoints: [{
                    endTime: [1700000000, 0],
                    attributes: {},
                    value: 52428800,
                }],
            }]);

            const callback = jest.fn();
            exporter.export(rm, callback);

            expect(callback).toHaveBeenCalledWith({ code: ExportResultCode.SUCCESS });

            const tsMsg = sentMessages.find(m => m.event === 'timeseries') as TimeSeriesMetricsMessage;
            expect(tsMsg).toBeDefined();
            expect(tsMsg.data).toHaveLength(1);
            expect(tsMsg.data[0]).toMatchObject({
                type: 'process.runtime.nodejs.memory.heap.used',
                value: 52428800,
                unit: 'By',
            });
        });

        it('should forward multiple known gauge metrics', () => {
            const rm = createResourceMetrics([
                {
                    name: 'process.runtime.nodejs.memory.heap.total',
                    unit: 'By',
                    dataPointType: DataPointType.GAUGE,
                    dataPoints: [{ endTime: [1700000000, 0], attributes: {}, value: 104857600 }],
                },
                {
                    name: 'nodejs.eventloop.delay.mean',
                    unit: 'ms',
                    dataPointType: DataPointType.GAUGE,
                    dataPoints: [{ endTime: [1700000000, 0], attributes: {}, value: 1.5 }],
                },
            ]);

            const callback = jest.fn();
            exporter.export(rm, callback);

            const tsMessages = sentMessages.filter(m => m.event === 'timeseries');
            expect(tsMessages).toHaveLength(2);
        });
    });

    describe('Unknown Metrics', () => {
        it('should ignore unknown metric names', () => {
            const rm = createResourceMetrics([{
                name: 'some.unknown.metric',
                dataPointType: DataPointType.GAUGE,
                dataPoints: [{ endTime: [0, 0], attributes: {}, value: 42 }],
            }]);

            const callback = jest.fn();
            exporter.export(rm, callback);

            expect(sentMessages).toHaveLength(0);
            expect(callback).toHaveBeenCalledWith({ code: ExportResultCode.SUCCESS });
        });
    });

    describe('Histogram Metrics', () => {
        it('should skip histogram data point types', () => {
            const rm = createResourceMetrics([{
                name: 'process.runtime.nodejs.memory.heap.used',
                dataPointType: DataPointType.HISTOGRAM,
                dataPoints: [{ endTime: [0, 0], attributes: {}, value: { buckets: {} } }],
            }]);

            const callback = jest.fn();
            exporter.export(rm, callback);

            expect(sentMessages).toHaveLength(0);
        });

        it('should skip exponential histogram data point types', () => {
            const rm = createResourceMetrics([{
                name: 'process.runtime.nodejs.memory.heap.used',
                dataPointType: DataPointType.EXPONENTIAL_HISTOGRAM,
                dataPoints: [{ endTime: [0, 0], attributes: {}, value: {} }],
            }]);

            const callback = jest.fn();
            exporter.export(rm, callback);

            expect(sentMessages).toHaveLength(0);
        });
    });

    describe('Custom Metrics', () => {
        it('should forward custom cumulative metrics', () => {
            exporter.updateCustomMetrics([
                { type: 'cumulative', id: 'app.requests.total', attributes: ['method', 'status'], subject: 'custom-sub' },
            ]);

            const rm = createResourceMetrics([{
                name: 'app.requests.total',
                unit: '1',
                dataPointType: DataPointType.SUM,
                dataPoints: [{
                    endTime: [1700000000, 0],
                    attributes: { method: 'GET', status: '200', ignored: 'yes' },
                    value: 150,
                }],
            }]);

            const callback = jest.fn();
            exporter.export(rm, callback);

            const cumMsg = sentMessages.find(m => m.event === 'cumulative') as CumulativeMetricsMessage;
            expect(cumMsg).toBeDefined();
            expect(cumMsg.data[0]).toMatchObject({
                subject: 'custom-sub',
                type: 'app.requests.total',
                value: 150,
            });
            // Should only include filtered attributes
            expect(cumMsg.data[0].attributes).toEqual({ method: 'GET', status: '200' });
        });

        it('should forward custom timeseries metrics', () => {
            exporter.updateCustomMetrics([
                { type: 'timeseries', id: 'app.cpu.usage', attributes: ['core'], subject: 'cpu-sub' },
            ]);

            const rm = createResourceMetrics([{
                name: 'app.cpu.usage',
                unit: '%',
                dataPointType: DataPointType.GAUGE,
                dataPoints: [{
                    endTime: [1700000000, 0],
                    attributes: { core: '0' },
                    value: 45.2,
                }],
            }]);

            const callback = jest.fn();
            exporter.export(rm, callback);

            const tsMsg = sentMessages.find(m => m.event === 'timeseries') as TimeSeriesMetricsMessage;
            expect(tsMsg).toBeDefined();
            expect(tsMsg.data[0]).toMatchObject({
                subject: 'cpu-sub',
                type: 'app.cpu.usage',
                value: 45.2,
            });
        });

        it('should update custom metric specs when updateCustomMetrics is called', () => {
            exporter.updateCustomMetrics([
                { type: 'cumulative', id: 'old.metric', attributes: [], subject: 's1' },
            ]);

            // Replace with new specs
            exporter.updateCustomMetrics([
                { type: 'timeseries', id: 'new.metric', attributes: [], subject: 's2' },
            ]);

            const rmOld = createResourceMetrics([{
                name: 'old.metric',
                dataPointType: DataPointType.SUM,
                dataPoints: [{ endTime: [0, 0], attributes: {}, value: 1 }],
            }]);
            const rmNew = createResourceMetrics([{
                name: 'new.metric',
                dataPointType: DataPointType.GAUGE,
                dataPoints: [{ endTime: [0, 0], attributes: {}, value: 2 }],
            }]);

            const callback = jest.fn();
            exporter.export(rmOld, callback);
            expect(sentMessages).toHaveLength(0); // old spec no longer active

            exporter.export(rmNew, callback);
            expect(sentMessages).toHaveLength(1);
        });
    });

    describe('Service Subject Hashing', () => {
        it('should derive service subject from resource attributes', () => {
            const rm = createResourceMetrics([{
                name: 'process.runtime.nodejs.memory.heap.used',
                unit: 'By',
                dataPointType: DataPointType.GAUGE,
                dataPoints: [{ endTime: [0, 0], attributes: {}, value: 100 }],
            }], {
                'service.name': 'my-svc',
                'service.namespace': 'ns',
                'deployment.environment': 'prod',
            });

            const callback = jest.fn();
            exporter.export(rm, callback);

            const tsMsg = sentMessages.find(m => m.event === 'timeseries');
            expect(tsMsg.data[0].subject).toBeDefined();
            expect(typeof tsMsg.data[0].subject).toBe('string');
            expect(tsMsg.data[0].subject.length).toBe(64); // SHA256 hex
        });

        it('should derive the same service subject from deployment.environment.name as from the older deployment.environment', () => {
            const metric = [{
                name: 'process.runtime.nodejs.memory.heap.used',
                unit: 'By',
                dataPointType: DataPointType.GAUGE,
                dataPoints: [{ endTime: [0, 0] as [number, number], attributes: {}, value: 100 }],
            }];

            exporter.export(createResourceMetrics(metric, {
                'service.name': 'my-svc', 'service.namespace': 'ns', 'deployment.environment': 'prod',
            }), jest.fn());
            const hashFromLegacyKey = sentMessages.find(m => m.event === 'timeseries').data[0].subject;

            sentMessages.length = 0;
            exporter = new ComprehendMetricsExporter(mockConnection);
            exporter.export(createResourceMetrics(metric, {
                'service.name': 'my-svc', 'service.namespace': 'ns', 'deployment.environment.name': 'prod',
            }), jest.fn());
            const hashFromModernKey = sentMessages.find(m => m.event === 'timeseries').data[0].subject;

            expect(hashFromModernKey).toBe(hashFromLegacyKey);
        });

        it('should prefer deployment.environment.name over deployment.environment when both are present', () => {
            const metric = [{
                name: 'process.runtime.nodejs.memory.heap.used',
                unit: 'By',
                dataPointType: DataPointType.GAUGE,
                dataPoints: [{ endTime: [0, 0] as [number, number], attributes: {}, value: 100 }],
            }];

            exporter.export(createResourceMetrics(metric, {
                'service.name': 'my-svc', 'service.namespace': 'ns', 'deployment.environment.name': 'prod',
            }), jest.fn());
            const hashFromModernOnly = sentMessages.find(m => m.event === 'timeseries').data[0].subject;

            sentMessages.length = 0;
            exporter = new ComprehendMetricsExporter(mockConnection);
            exporter.export(createResourceMetrics(metric, {
                'service.name': 'my-svc', 'service.namespace': 'ns',
                'deployment.environment': 'staging', // should be ignored in favor of the modern key below
                'deployment.environment.name': 'prod',
            }), jest.fn());
            const hashFromBoth = sentMessages.find(m => m.event === 'timeseries').data[0].subject;

            expect(hashFromBoth).toBe(hashFromModernOnly);
        });

        it('should skip known metrics when no service.name in resource', () => {
            const rm = createResourceMetrics([{
                name: 'process.runtime.nodejs.memory.heap.used',
                dataPointType: DataPointType.GAUGE,
                dataPoints: [{ endTime: [0, 0], attributes: {}, value: 100 }],
            }], {}); // No service.name

            const callback = jest.fn();
            exporter.export(rm, callback);

            expect(sentMessages).toHaveLength(0);
        });
    });

    describe('Aggregation Temporality', () => {
        it('should return CUMULATIVE for all instrument types', () => {
            for (const instrumentType of [
                InstrumentType.COUNTER,
                InstrumentType.HISTOGRAM,
                InstrumentType.OBSERVABLE_GAUGE,
                InstrumentType.OBSERVABLE_COUNTER,
                InstrumentType.GAUGE,
            ]) {
                expect(exporter.selectAggregationTemporality(instrumentType))
                    .toBe(AggregationTemporality.CUMULATIVE);
            }
        });
    });

    describe('Lifecycle', () => {
        it('should resolve forceFlush', async () => {
            await expect(exporter.forceFlush()).resolves.toBeUndefined();
        });

        it('should resolve shutdown', async () => {
            await expect(exporter.shutdown()).resolves.toBeUndefined();
        });
    });
});
