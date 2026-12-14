# comprehend-telemetry

OpenTelemetry integration for [comprehend.dev](https://comprehend.dev/) - automatically capture and analyze your Python application's architecture, performance, and runtime metrics.

## Installation

```bash
pip install comprehend-telemetry
```

## Quick Start

### Starting from scratch

If you don't have OpenTelemetry set up yet, here's a complete setup:

```bash
pip install comprehend-telemetry opentelemetry-api opentelemetry-sdk opentelemetry-instrumentation
# Install instrumentation for the libraries your application uses (Flask, requests, psycopg2, ...)
opentelemetry-bootstrap -a install
```

```python
import atexit
import os
from opentelemetry import metrics, trace
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.metrics import MeterProvider
from opentelemetry.sdk.metrics.export import PeriodicExportingMetricReader
from opentelemetry.sdk.resources import Resource
from opentelemetry.instrumentation.auto_instrumentation import initialize
from comprehend_telemetry import ComprehendSDK

# Set up OpenTelemetry with your service information
resource = Resource.create({
    "service.name": "my-python-service",
    "service.namespace": "production",
    "deployment.environment.name": "prod"
})

comprehend = ComprehendSDK(
    organization='your-org',
    token=os.getenv("COMPREHEND_SDK_TOKEN"),
    debug=True  # Optional: enable debug logging (or pass a custom logger function)
)

tracer_provider = TracerProvider(resource=resource)
tracer_provider.add_span_processor(comprehend.get_span_processor())
trace.set_tracer_provider(tracer_provider)

meter_provider = MeterProvider(
    resource=resource,
    metric_readers=[
        PeriodicExportingMetricReader(
            comprehend.get_metrics_exporter(),
            export_interval_millis=15000,
        )
    ],
)
metrics.set_meter_provider(meter_provider)

# Activate the installed instrumentation, once the providers are set
initialize()

# Graceful shutdown
def shutdown():
    comprehend.shutdown()
    meter_provider.shutdown()
    tracer_provider.shutdown()

atexit.register(shutdown)
```

### Adding to existing OpenTelemetry setup

If you already have OpenTelemetry configured, create a `ComprehendSDK` instance and add its processor and exporter:

```python
import os
from comprehend_telemetry import ComprehendSDK

comprehend = ComprehendSDK(
    organization='your-org',
    token=os.getenv("COMPREHEND_SDK_TOKEN"),
)

# Add to your existing tracer provider:
tracer_provider.add_span_processor(comprehend.get_span_processor())

# Add a metric reader for comprehend.dev; a MeterProvider takes its readers
# when it is created, so include it in your existing metric_readers list:
from opentelemetry.sdk.metrics.export import PeriodicExportingMetricReader

metric_reader = PeriodicExportingMetricReader(
    comprehend.get_metrics_exporter(),
    export_interval_millis=15000,
)
meter_provider = MeterProvider(
    resource=resource,
    metric_readers=[
        # ... your existing readers
        metric_reader,
    ],
)
```

### Process metrics (CPU and memory)

For process-level CPU and memory metrics, add `opentelemetry-instrumentation-system-metrics`:

```bash
pip install opentelemetry-instrumentation-system-metrics
```

```python
from opentelemetry.instrumentation.system_metrics import (
    SystemMetricsInstrumentor,
    _DEFAULT_CONFIG,
)

# Disable everything in the default config, then re-enable only what we want.
# A partial config is not sufficient: the instrumentor registers callbacks for
# all metrics in _DEFAULT_CONFIG and looks them up at collection time, so any
# missing key causes a KeyError.
config = {k: [] for k in _DEFAULT_CONFIG}
config.update({
    "process.cpu.time": ["user", "system"],
    "process.cpu.utilization": None,
    "process.memory.usage": None,
    "process.memory.virtual": None,
})
SystemMetricsInstrumentor(config=config).instrument()
```

This collects `process.cpu.time`, `process.cpu.utilization`, `process.memory.usage`, and `process.memory.virtual`, while disabling system-wide CPU, memory, disk, and network metrics to avoid unnecessary overhead.

### Service instance identity

Set `service.instance.id` in your resource to give each running process a unique identity that changes on every restart. This lets comprehend.dev distinguish between different instances of the same service and track restarts over time:

```python
import uuid
from opentelemetry.sdk.resources import Resource

resource = Resource.create({
    "service.name": "my-python-service",
    "service.instance.id": str(uuid.uuid4()),
})
```

There is no automatic detector for `service.instance.id` in the Python OTel SDK (unlike Node.js, which has `serviceInstanceIdDetector`), so generating a UUID at startup is the recommended approach.

### Kubernetes resources

For k8s identity attributes that cannot be read from the host (pod name, namespace, node), use the Kubernetes Downward API to inject them as `OTEL_RESOURCE_ATTRIBUTES`:

```yaml
env:
  - name: OTEL_RESOURCE_ATTRIBUTES
    value: k8s.pod.name=$(POD_NAME),k8s.namespace.name=$(POD_NAMESPACE),k8s.node.name=$(NODE_NAME)
  - name: POD_NAME
    valueFrom:
      fieldRef:
        fieldPath: metadata.name
  - name: POD_NAMESPACE
    valueFrom:
      fieldRef:
        fieldPath: metadata.namespace
  - name: NODE_NAME
    valueFrom:
      fieldRef:
        fieldPath: spec.nodeName
```

## Configuration

Set your comprehend.dev SDK token as an environment variable:

```bash
export COMPREHEND_SDK_TOKEN=your-token-here
```

**Note:** In production environments, the token should be stored in a secure secret management system (such as AWS Secrets Manager, HashiCorp Vault, Azure Key Vault, Kubernetes Secrets, or your cloud provider's secret management service) and injected into the environment through your container orchestrator's workload definition or service configuration.

## What it captures

This integration automatically captures:

- **HTTP Routes** - API endpoints and their usage patterns
- **Database Operations** - SQL queries (analysis done server-side)
- **Service Dependencies** - HTTP client calls to external services
- **Performance Metrics** - Request durations, response codes, error rates
- **Service Architecture** - Automatically maps your service relationships
- **Trace Spans** - Span identity and parent relationships for connecting observations to traces
- **Runtime Metrics** - Process CPU and memory metrics
- **Custom Metrics** - Server-configured custom metric and span collection

## Requirements

- Python 3.8+
- OpenTelemetry SDK (peer dependencies: `opentelemetry-api`, `opentelemetry-sdk`)

## Framework Support

Works with any Python framework that supports OpenTelemetry auto-instrumentation:

- FastAPI
- Django
- Flask
- SQLAlchemy
- Requests
- HTTPx
- psycopg2
- And more...

## Learn More

- Visit [comprehend.dev](https://comprehend.dev/) for documentation and to get your SDK token
- [OpenTelemetry Python Documentation](https://opentelemetry-python.readthedocs.io/)

## Development

See [DEVELOPMENT.md](DEVELOPMENT.md) for development setup and release instructions.

## License

This SDK is source available under the [Business Source License 1.1](LICENSE): you may read,
build, modify and redistribute it, and you may use it in production under the Additional Use Grant,
which covers everything except feeding collected data to a product or service competing with
comprehend.dev. Four years after a version is published, that version becomes available under the
Apache License, Version 2.0.
