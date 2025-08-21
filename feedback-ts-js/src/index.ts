import {ComprehendFeedback} from "./ComprehendFeedback";

// We have a singleton instance per organization. In most apps that will only ever be a single instance,
// but be composable just in case.
const feedbackByOrganization = new Map<string, ComprehendFeedback>();

/**
 * Registers the API token for a comprehend.dev organization to use when ingesting feedback. This must be
 * called before any feedback ingestion will work.
 * @param organization The comprehend organization name
 * @param key The comprehend.dev API key
 */
export function setComprehendFeedbackAPIKey(organization: string, key: string) {
    const existing = feedbackByOrganization.get(organization);
    if (existing) {
        existing.setComprehendAPIKey(key);
    }
    else {
        feedbackByOrganization.set(organization, new ComprehendFeedback(organization, key));
    }
}

/**
 * Get the comprehend.dev feedback ingestion object for a given organization. This returns a singleton object
 * for the organization, and so is cheap. The API key must have been set for the organization before any
 * feedback will be ingested.
 * @param organization The comprehend organization name
 */
export function comprehendFeedback(organization: string) {
    let feedback = feedbackByOrganization.get(organization);
    if (!feedback) {
        feedback = new ComprehendFeedback(organization);
        feedbackByOrganization.set(organization, feedback);
    }
    return feedback;
}
