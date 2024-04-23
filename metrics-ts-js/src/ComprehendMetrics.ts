import {AggregationTemporalityPreference, OTLPMetricExporter} from "@opentelemetry/exporter-metrics-otlp-http";
import {getMetricsServer} from "./server";
import {MeterProvider, PeriodicExportingMetricReader} from "@opentelemetry/sdk-metrics";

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

/**
 * Coordinates metrics ingestion to comprehend.dev. Do not create this directly, but instead call the
 * {@code comprehendMetrics} function.
 */
export class ComprehendMetrics {
    private readonly organization: string;
    private key?: string;
    private defaultExportInterval = 1000;
    private exporter?: OTLPMetricExporter;
    private providers = new Map<number, MeterProvider>();

    constructor(organization: string, key?: string) {
        this.organization = organization;
        this.key = key;
    }

    private getExporter(): OTLPMetricExporter | undefined {
        if (!this.exporter) {
            if (this.key) {
                this.exporter = new OTLPMetricExporter({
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

    private getProvider(interval = this.defaultExportInterval): MeterProvider | undefined {
        let provider = this.providers.get(interval);
        if (!provider) {
            let exporter = this.getExporter();
            if (exporter) {
                provider = new MeterProvider({
                    readers: [new PeriodicExportingMetricReader({
                        exporter: exporter,
                        exportIntervalMillis: interval,
                    })]
                });
                this.providers.set(interval, provider);
            }
        }
        return provider;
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

        // TODO
    }

    /**
     * Report one or more values for a histogram metric.
     * @param metric The metric name, of the form {@code document#some/element/metric}
     * @param value The value or values to report; they will be bucketed and reported
     * @param facets Facet values for the metric
     */
    histogram(metric: MetricName, value: number | number[], facets?: Facets) {
        // TODO
    }

    /**
     * Report the latest value for a time series metric.
     * @param metric The metric name, of the form {@code document#some/element/metric}
     * @param value The value to report
     * @param facets Facet values for the metric
     */
    timeSeries(metric: MetricName, value: number, facets?: Facets) {
        // TODO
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
        // TODO
        return () => {};
    }
}
