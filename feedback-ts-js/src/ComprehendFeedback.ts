import {getFeedbackServer} from "./server";

/**
 * The name of the comprehend.dev document that the feedback is associated with.
 */
export type DocumentName = string;

/**
 * The path to the comprehend.dev element within the document that the feedback is reported for.
 */
export type ElementPath = string;

/**
 * The name of the comprehend.dev feedback. Typically one copies this from the comprehend.dev application.
 */
export type FeedbackName = `${DocumentName}#${ElementPath}`;

export enum FeedbackKind {
    message = 'message',
    rating = 'rating',
    choice = 'choice',
};

/**
 * Coordinates feedback ingestion to comprehend.dev. Do not create this directly, but instead call the
 * {@code comprehendFeedback} function.
 */
export class ComprehendFeedback {
    private readonly organization: string;
    private key?: string;

    constructor(organization: string, key?: string) {
        this.organization = organization;
        this.key = key;
    }

    /**
     * Set the comprehend.dev API key for feedback ingestion. This method is usually not called directly,
     * but rather the utility function {@code setComprehendFeedbackAPIKey} is used.
     * @param key The comprehend.dev API key
     */
    setComprehendAPIKey(key: string) {
        this.key = key;
    }

    /**
     * Send some feedback to comprehend.dev.
     * @param element The element in the architecture diagram or product description that this feedback is for.
     * @param kind The kind of feedback ("message", "rating" or "choice").
     * @param feedback The feedback (a message, rating or choice).
     * @param cookie A unique identifier for routing replies to the user giving the feedback.
     * @param timestamp The optional timestamp that should be associated with the feedback.
     */
    async send(target: FeedbackName, kind: FeedbackKind, feedback: string, cookie: string, timestamp?: Date) {
        const { document, element } = parseFeedback(target);
        const body: {kind: FeedbackKind, event: {message: string, cookie: string, timestamp?: Date}} = {
            kind,
            event: {
                message: feedback,
                cookie,
            },
        };
        if (timestamp)
            body.event.timestamp = timestamp;
        const request = new Request(
            getFeedbackServer() + `/${encodeURIComponent(this.organization)}/feedback/${encodeURIComponent(document)}/${encodeURIComponent(element)}`,
            {
                method: "POST",
                headers: {
                    "Content-Type": "application/json",
                },
                body: JSON.stringify(body),
            }
        );
        if (this.key)
            request.headers.append("Authorization", `Bearer ${this.key}`);
        return fetch(request);
    }

}

function parseFeedback(feedback: FeedbackName): { document: DocumentName, element: ElementPath } {
    let parts = feedback.split("#", 2);
    if (parts.length != 2) {
        throw new Error("Invalid FeedbackName. Should be like document#elementPath, e.g. arch#webapp/login");
    }
    return { document: parts[0], element: parts[1] };
}
