let server = 'https://ingestion.comprehend.dev';

export function getMetricsServer() {
    return server;
}

export function overrideMetricsServer(override: string) {
    if (override.endsWith('/'))
        override = override.substring(0, -1);
    server = override;
}
