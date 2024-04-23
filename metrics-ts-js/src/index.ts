import {ComprehendMetrics} from "./ComprehendMetrics";

// We have a singleton instance per organization. In most apps that will only ever be a single instance,
// but be composable just in case.
const metricsByOrganization = new Map<string, ComprehendMetrics>();

/**
 * Registers the API token for a comprehend.dev organization to use when ingesting metrics. This must be
 * called before any metrics ingestion will work.
 * @param organization The comprehend organization name
 * @param key The comprehend.dev API key
 */
export function setComprehendMetricsAPIKey(organization: string, key: string) {
    let existing = metricsByOrganization.get(organization);
    if (existing) {
        existing.setComprehendAPIKey(key);
    }
    else {
        metricsByOrganization.set(organization, new ComprehendMetrics(organization, key));
    }
}

/**
 * Get the comprehend.dev metrics ingestion object for a given organization. This returns a singleton object
 * for the organization, and so is cheap. The API key must have been set for the organization before any
 * metrics will be ingested.
 * @param organization The comprehend organization name
 */
export function comprehendMetrics(organization: string) {
    let metrics = metricsByOrganization.get(organization);
    if (!metrics) {
        metrics = new ComprehendMetrics(organization);
        metricsByOrganization.set(organization, metrics);
    }
    return metrics;
}
