let server = 'https://ingestion.comprehend.dev/';

export function getMetricsServer() {
    return server;
}

export function overrideMetricsServer(override: string) {
    server = override;
}
