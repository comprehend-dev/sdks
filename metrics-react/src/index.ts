import {useEffect, useRef, useState} from "react";
import {Facets, MetricName} from "@comprehend/metrics/lib/ComprehendMetrics";
import {comprehendMetrics} from "@comprehend/metrics";

// Sometimes a component mounts, unmounts, and remounts rapidly before things stabilize. Make sure we
// only count mounts that persist for at least half a second.
const MOUNT_DEBOUNCE_MILLIS = 500;

/**
 * Increments the specified count metric each time the component is mounted. This can be useful for reporting
 * the number of usages of features whose role is to display data.
 * @param organization The comprehend organization name
 * @param metric The metric name, of the form {@code document#some/element/metric}
 * @param facets Facet values for the metric
 */
export function useCountMetricOnMount(organization: string, metric: MetricName, facets?: Facets) {
    useEffect(() => {
        let handle = setTimeout(() => comprehendMetrics(organization).count(metric, facets), MOUNT_DEBOUNCE_MILLIS);
        return () => clearTimeout(handle);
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
            let durationInMillis = Date.now() - startTime;
            if (durationInMillis > MOUNT_DEBOUNCE_MILLIS) {
                const durationInSeconds = Math.round(durationInMillis / 1000);
                comprehendMetrics(organization).histogram(metric, durationInSeconds, facets);
            }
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
            if (elapsedRef.current > MOUNT_DEBOUNCE_MILLIS) {
                const durationInSeconds = Math.round(elapsedRef.current / 1000);
                comprehendMetrics(organization).histogram(metric, durationInSeconds, facets);
            }
        };
    }, []);
}

/**
 * Increment a count metric when the component unmounts, and set a facet value that reports an outcome. This is
 * useful in situations where a component models a process which may or may not be completed. The hook returns a
 * function that can be called with a facet value, which will be reported. If the function is called multiple times
 * before the component unmounts, the value of the final call will be used. If the function is not called, the
 * default facet value will be ingested with the count.
 *
 * For example, consider a component with a signup form. The signup feature has a metric defined with a facet
 * named {@code outcome} with values {@code abandoned}, {@code completed}, and {@code error}, with the default
 * value being {@code abandoned}. A user who looks at the form then navigates away without completing it would
 * ingest a count value with the facet set to {@code abandoned}. If the user completed the signup, then an event
 * handler would call the returned function with {@code completed}, which would be ingested upon unmount of the
 * form. If the signup failed because of an error from the server, the returned function would be called with
 * {@code error}. However, if the user retried and the function was called again with {@code completed}, then that
 * would be recorded.
 * @param organization The comprehend organization name
 * @param metric The metric name, of the form {@code document#some/element/metric}
 * @param facets Facet values for the metric aside from the outcome facet
 * @param outcomeFacet The name of the facet that represents the outcome of the process; defaults to {@code outcome}
 * @param defaultOutcomeFacetValue The facet value to ingest on unmount of none is set; defaults to {@code abandoned}
 */
export function useCountMetricWithOutcome(organization: string, metric: MetricName, facets?: Facets,
                                          outcomeFacet = "outcome",
                                          defaultOutcomeFacetValue = "abandoned"): (outcome: string) => void {
    const [outcome, setOutcome] = useState(defaultOutcomeFacetValue);
    useEffect(() => {
        let mountTime = Date.now();
        return () => {
            if (Date.now() - mountTime > MOUNT_DEBOUNCE_MILLIS) {
                comprehendMetrics(organization).count(metric, {
                    ...facets,
                    [outcomeFacet]: outcome
                });
            }
        };
    }, []);
    return setOutcome;
}
