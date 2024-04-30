import {Counter, Histogram, Meter, ObservableCallback, ObservableGauge} from "@opentelemetry/api";
import {ExportResult, ExportResultCode} from '@opentelemetry/core';
import {AggregationTemporalityPreference, OTLPMetricExporter} from "@opentelemetry/exporter-metrics-otlp-http";
import {MeterProvider, PeriodicExportingMetricReader, ResourceMetrics} from "@opentelemetry/sdk-metrics";
import {getMetricsServer} from "./server";

/**
 * The name of the comprehend.dev document that the metric is associated with.
 */
export type DocumentName = string;

/**
 * The path to the comprehend.dev metric element within the document.
 */
export type ElementPath = string;

/**
 * The name of the comprehend.dev metric. Typically one copies this from the comprehend.dev application.
 */
export type MetricName = `${DocumentName}#${ElementPath}`;

/**
 * Facet values to report with the metric. The facets should be registered on comprehend.dev before
 * ingestion.
 */
export type Facets = { [facetName: string]: string };

/**
 * A function called to stop collection of a metric.
 */
export type CollectionStopper = () => void;

interface ProviderWithMeters {
    provider: MeterProvider,
    meters: Map<DocumentName, MeterWithInstruments>
}

interface MeterWithInstruments {
    meter: Meter,
    counters: Map<ElementPath, Counter>
    histograms: Map<ElementPath, Histogram>
    timeSeries: Map<ElementPath, ObservableGauge>
}

class QuietOTLPMetricExporter extends OTLPMetricExporter {
    export(metrics: ResourceMetrics, resultCallback: (result: ExportResult) => void) {
        // The default behavior is to send metrics to the backend even if there is nothing new to say. That is quite
        // wasteful in situations where there is no user interaction in a frontend application, for example, and
        // thus no new data.
        if (metrics.scopeMetrics.length > 0) {
            super.export(metrics, resultCallback);
        }
        else {
            resultCallback({ code: ExportResultCode.SUCCESS });
        }
    }
}

/**
 * Coordinates metrics ingestion to comprehend.dev. Do not create this directly, but instead call the
 * {@code comprehendMetrics} function.
 */
export class ComprehendMetrics {
    private readonly organization: string;
    private key?: string;
    private defaultExportInterval = 2000;
    private exporter?: OTLPMetricExporter;
    private providersAndMeters = new Map<number, ProviderWithMeters>();

    constructor(organization: string, key?: string) {
        this.organization = organization;
        this.key = key;
    }

    private getExporter(): OTLPMetricExporter | undefined {
        if (!this.exporter) {
            if (this.key) {
                this.exporter = new QuietOTLPMetricExporter({
                    url: `${getMetricsServer()}/${encodeURIComponent(this.organization)}/metrics`,
                    headers: {
                        'Content-Type': 'application/json',
                        'Authorization': `Bearer ${this.key}`
                    },
                    temporalityPreference: AggregationTemporalityPreference.DELTA
                });
            }
            else {
                console.warn("comprehend.dev metrics ingestion key not set");
            }
        }
        return this.exporter;
    }

    private getMeterWithInstruments(document: DocumentName, interval = this.defaultExportInterval): MeterWithInstruments | undefined {
        // Ensure we have a provider for the desired interval.
        let forInterval = this.providersAndMeters.get(interval);
        if (!forInterval) {
            let exporter = this.getExporter();
            if (!exporter)
                return undefined;
            let provider = new MeterProvider({
                readers: [new PeriodicExportingMetricReader({
                    exporter: exporter,
                    exportIntervalMillis: interval,
                })]
            });
            forInterval = {
                provider,
                meters: new Map()
            };
            this.providersAndMeters.set(interval, forInterval);
        }

        // Ensure we have a meter for the specified document.
        let meterWithInstruments = forInterval.meters.get(document);
        if (!meterWithInstruments) {
            let meter = forInterval.provider.getMeter(`comprehend://${encodeURIComponent(this.organization)}/${encodeURIComponent(document)}`);
            meterWithInstruments = {
                meter,
                counters: new Map(),
                histograms: new Map(),
                timeSeries: new Map()
            };
            forInterval.meters.set(document, meterWithInstruments);
        }
        return meterWithInstruments;
    }

    /**
     * Set the comprehend.dev API key for metrics ingestion. This method is usually not called directly,
     * but rather the utility function {@code setComprehendMetricsAPIKey} is used.
     * @param key The comprehend.dev API key
     */
    setComprehendAPIKey(key: string) {
        this.key = key;
    }

    /**
     * Increment a count metricc, indicating that the counted action has occurred.
     * @param metric The metric name, of the form {@code document#some/element/metric}
     * @param facets Facet values for the metric
     */
    count(metric: MetricName, facets?: Facets): void;

    /**
     * Increment a count metric by a number, indicating that the counted action has occurred.
     * @param metric The metric name, of the form {@code document#some/element/metric}
     * @param occurrences The number of times the counted action occurred
     * @param facets Facet values for the metric
     */
    count(metric: MetricName, occurrences: number, facets?: Facets): void;

    /** @internal */
    count(metric: MetricName, occurrencesOrFacets?: number | Facets, facets?: Facets) {
        // Sort out parameters.
        let occurrences = 1;
        if (typeof occurrencesOrFacets === 'number') {
            occurrences = occurrencesOrFacets;
        }
        else {
            facets = occurrencesOrFacets;
        }
        facets ||= {};

        // Use existing counter if any, otherwise create it.
        let { document, element } = parseMetric(metric);
        let meterWithInstruments = this.getMeterWithInstruments(document);
        if (!meterWithInstruments)
            return;
        let counter = meterWithInstruments.counters.get(element);
        if (!counter) {
            counter = meterWithInstruments.meter.createCounter(element);
            meterWithInstruments.counters.set(element, counter);
        }
        counter.add(occurrences, facets);
    }

    /**
     * Report one or more values for a histogram metric.
     * @param metric The metric name, of the form {@code document#some/element/metric}
     * @param value The value or values to report; they will be bucketed and reported
     * @param facets Facet values for the metric
     */
    histogram(metric: MetricName, value: number | number[], facets?: Facets) {
        // Use existing histogram if any, otherwise create it.
        let { document, element } = parseMetric(metric);
        let meterWithInstruments = this.getMeterWithInstruments(document);
        if (!meterWithInstruments)
            return;
        let histogram = meterWithInstruments.histograms.get(element);
        if (!histogram) {
            histogram = meterWithInstruments.meter.createHistogram(element);
            meterWithInstruments.histograms.set(element, histogram);
        }
        if (Array.isArray(value)) {
            for (let singleValue of value) {
                histogram.record(singleValue, facets);
            }
        }
        else {
            histogram.record(value, facets);
        }
    }

    /**
     * Report the latest value for a time series metric.
     * @param metric The metric name, of the form {@code document#some/element/metric}
     * @param value The value to report
     * @param facets Facet values for the metric
     */
    timeSeries(metric: MetricName, value: number, facets?: Facets) {
        // There's not a way to just ingest a value, so subscribe a one-off reporter.
        const observable = this.observableForTimeSeries(metric);
        if (observable) {
            const reporter: ObservableCallback = o => {
                o.observe(value, facets);
                observable.removeCallback(reporter);
            }
            observable.addCallback(reporter);
        }
    }

    /**
     * Register a callback that will be invoked at the specified period in order to obtain the current value for
     * a time series.
     * @param metric The metric name, of the form {@code document#some/element/metric}
     * @param intervalMillis How often, in milliseconds, to invoke the collector function
     * @param collector The collector function, which returns either the sample value or a Promise that produces it
     * @param facets Facet values for the metric
     */
    startTimeSeriesCollector(metric: MetricName, intervalMillis: number, collector: () => number | Promise<number>,
                             facets?: Facets): CollectionStopper {
        const observable = this.observableForTimeSeries(metric, intervalMillis);
        if (observable) {
            const reporter: ObservableCallback = o => {
                let value = collector();
                if (value instanceof Promise) {
                    value.then(asyncValue => o.observe(asyncValue, facets));
                }
                else {
                    o.observe(value, facets);
                }
            };
            observable.addCallback(reporter);
            return () => observable.removeCallback(reporter);
        }
        else {
            return () => {};
        }
    }

    private observableForTimeSeries(metric: MetricName, intervalMillis?: number) {
        // Use existing observable if any, otherwise create it.
        let { document, element } = parseMetric(metric);
        let meterWithInstruments = this.getMeterWithInstruments(document);
        if (!meterWithInstruments)
            return;
        let observable = meterWithInstruments.timeSeries.get(element);
        if (!observable) {
            observable = meterWithInstruments.meter.createObservableGauge(element);
            meterWithInstruments.timeSeries.set(element, observable);
        }
        return observable;
    }
}

function parseMetric(metric: MetricName): { document: DocumentName, element: ElementPath } {
    let parts = metric.split("#", 2);
    return { document: parts[0], element: parts[1] };
}
