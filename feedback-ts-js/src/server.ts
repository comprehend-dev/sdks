let server = 'https://ingestion.comprehend.dev';

export function getFeedbackServer() {
    return server;
}

export function overrideFeedbackServer(override: string) {
    if (override.endsWith('/'))
        override = override.substring(0, -1);
    server = override;
}
