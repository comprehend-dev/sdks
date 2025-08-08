# @comprehend/telemetry-browser

Integration of comprehend.dev with OpenTelemetry in browser environments. This package enables automatic collection of network request telemetry data from web applications to provide live architecture insights.

## Installation

```bash
npm install @comprehend/telemetry-browser
```

## Quick Start

```typescript
import { ComprehendDevSpanProcessor } from '@comprehend/telemetry-browser';
import { WebTracerProvider } from '@opentelemetry/sdk-trace-web';
import { getWebAutoInstrumentations } from '@opentelemetry/auto-instrumentations-web';
import { registerInstrumentations } from '@opentelemetry/instrumentation';
import { resourceFromAttributes } from "@opentelemetry/resources";

// Initialize the tracer provider with the comprehend.dev span exporter
const provider = new WebTracerProvider({
    resource: resourceFromAttributes({
        "service.name": "web-fronted" // Set this to what you prefer
    }),
    spanProcessors: [new ComprehendDevSpanProcessor({
        organization: 'your-org-name',
        token: 'your-api-token',
        debug: false // Set to true for debugging
    })]
});

// Register the tracer provider
provider.register();

// Enable automatic instrumentation for browser
registerInstrumentations({
    instrumentations: [
        getWebAutoInstrumentations({
            // Configure which instrumentations to enable
            '@opentelemetry/instrumentation-fetch': {},
            '@opentelemetry/instrumentation-xml-http-request': {},
        }),
    ],
});
```

## What it Tracks

The telemetry browser package automatically captures:

- **Network Requests**: HTTP calls made via `fetch()` and `XMLHttpRequest`
- **Service Discovery**: Identifies your browser application as a service
- **Request Metrics**: Duration, status codes, request/response sizes
- **Error Information**: Captures and reports network errors

## Configuration Options

### ComprehendDevSpanProcessor Options

```typescript
interface Options {
    organization: string;          // Your comprehend.dev organization name
    token: string;                // Your API token
    debug?: boolean | ((message: string) => void); // Debug logging
}
```

### Debug Mode

```typescript
// Boolean debug (logs to console)
new ComprehendDevSpanProcessor({
    organization: 'my-org',
    token: 'token-123',
    debug: true
});

// Custom debug function
new ComprehendDevSpanProcessor({
    organization: 'my-org',
    token: 'token-123',
    debug: (message) => console.log('[Telemetry]', message)
});
```

## Browser Compatibility

This package supports modern browsers with:

- ECMAScript 2022 features
- WebSocket API
- Fetch API and XMLHttpRequest

## Security

- Only architectural patterns and performance metrics are collected
- No application data or personal information is transmitted

## TypeScript Support

This package includes full TypeScript definitions and supports TypeScript projects out of the box.

## License

LicenseRef-Proprietary-Audit

## Support

For support and questions, visit [comprehend.dev](https://comprehend.dev) or check the documentation.
