import {useEffect, useRef} from "react";
import {Facets, MetricName} from "@comprehend/metrics/lib/ComprehendMetrics";
import {comprehendMetrics} from "@comprehend/metrics";

/**
 * Increments the specified count metric each time the component is mounted. This can be useful for reporting
 * the number of usages of features whose role is to display data.
 * @param organization The comprehend organization name
 * @param metric The metric name, of the form {@code document#some/element/metric}
 * @param facets Facet values for the metric
 */
export function useCountMetricOnMount(organization: string, metric: MetricName, facets?: Facets) {
    useEffect(() => {
        comprehendMetrics(organization).count(metric, facets);
    }, []);
}

/**
 * Measures the number of seconds that the component is mounted for, and reports them as a histogram metric
 * value when the component is unmounted. This does not subtract time that the user does not have the tab
 * or window the component is mounted on visible; use the {@code useHistogramMetricWithVisibleDuration}
 * hook instead for a better estimate of the interaction time with the component.
 * @param organization The comprehend organization name
 * @param metric The metric name, of the form {@code document#some/element/metric}
 * @param facets Facet values for the metric
 */
export function useHistogramMetricWithMountedDuration(organization: string, metric: MetricName, facets?: Facets) {
    useEffect(() => {
        const startTime = Date.now();
        return () => {
            const endTime = Date.now();
            const durationInSeconds = Math.round((endTime - startTime) / 1000);
            comprehendMetrics(organization).histogram(metric, durationInSeconds, facets);
        };
    }, []);
}

/**
 * Measures the number of seconds that the component is both mounted and the enclosing document is visible.
 * (The document visibility is reported according to the Page Visibility API, which for example considers
 * the document as not visible when the user is looking at a different tab, or has their browser window
 * minimized). This is useful for measuring how the long user spends looking at or working with the
 * component.
 * @param organization The comprehend organization name
 * @param metric The metric name, of the form {@code document#some/element/metric}
 * @param facets Facet values for the metric
 */
export function useHistogramMetricWithVisibleDuration(organization: string, metric: MetricName, facets?: Facets) {
    const startTimeRef = useRef(Date.now());
    const elapsedRef = useRef(0);
    useEffect(() => {
        const handleVisibilityChange = () => {
            if (document.visibilityState === 'hidden') {
                // Pause the timer by updating the elapsed time when the page becomes hidden
                elapsedRef.current += Date.now() - startTimeRef.current;
            } else {
                // Resume the timer by setting the start time to now when the page becomes visible
                startTimeRef.current = Date.now();
            }
        };
        document.addEventListener('visibilitychange', handleVisibilityChange);

        return () => {
            // If unmounting and the tab is visible, update the elapsed time, then clear up the handler
            // and ingest.
            if (document.visibilityState === 'visible') {
                elapsedRef.current += Date.now() - startTimeRef.current;
            }
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            const durationInSeconds = Math.round(elapsedRef.current / 1000);
            comprehendMetrics(organization).histogram(metric, durationInSeconds, facets);
        };
    }, []);
}
