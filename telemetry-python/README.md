# comprehend-telemetry

OpenTelemetry integration for [comprehend.dev](https://comprehend.dev) - automatically capture and analyze your Python application's architecture and performance.

## Installation

```bash
pip install comprehend-telemetry
```

## Quick Start

### Starting from scratch

If you don't have OpenTelemetry set up yet, here's a complete setup:

```bash
pip install comprehend-telemetry opentelemetry-api opentelemetry-sdk opentelemetry-instrumentation
```

```python
import os
from opentelemetry import trace
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.resources import Resource
from comprehend_telemetry import ComprehendDevSpanProcessor

# Set up OpenTelemetry with your service information
resource = Resource.create({
    "service.name": "my-python-service",
    "service.namespace": "production",
    "deployment.environment": "prod"
})

tracer_provider = TracerProvider(resource=resource)

# Add comprehend.dev telemetry processor
if os.getenv("COMPREHEND_INGESTION_TOKEN"):
    comprehend_processor = ComprehendDevSpanProcessor(
        organization='your-org',  # Use your organization name
        token=os.getenv("COMPREHEND_INGESTION_TOKEN"),
        debug=True  # Optional: enable debug logging
    )
    tracer_provider.add_span_processor(comprehend_processor)

# Set as global tracer provider
trace.set_tracer_provider(tracer_provider)
```

You'll also want to install instrumentation libraries for your frameworks. For example, for FastAPI and PostgreSQL:

```bash
pip install opentelemetry-instrumentation-fastapi opentelemetry-instrumentation-psycopg2
```

Then instrument your application:

```python
from opentelemetry.instrumentation.fastapi import FastAPIInstrumentor
from opentelemetry.instrumentation.psycopg2 import Psycopg2Instrumentor

# After setting up the tracer provider above
FastAPIInstrumentor.instrument()
Psycopg2Instrumentor().instrument()
```

### Adding to existing OpenTelemetry setup

If you already have OpenTelemetry configured, simply add the ComprehendDevSpanProcessor to your existing tracer provider:

```python
import os
from comprehend_telemetry import ComprehendDevSpanProcessor

# Add to your existing tracer provider
if os.getenv("COMPREHEND_INGESTION_TOKEN"):
    comprehend_processor = ComprehendDevSpanProcessor(
        organization='your-org',
        token=os.getenv("COMPREHEND_INGESTION_TOKEN"),
        debug=False  # Optional
    )
    tracer_provider.add_span_processor(comprehend_processor)
```

## Configuration

Set your comprehend.dev ingestion token as an environment variable:

```bash
export COMPREHEND_INGESTION_TOKEN=your-ingestion-token-here
```

**Note:** In production environments, the token should be stored in a secure secret management system (such as AWS Secrets Manager, HashiCorp Vault, Azure Key Vault, Kubernetes Secrets, or your cloud provider's secret management service) and injected into the environment through your container orchestrator's workload definition or service configuration.

## What it captures

This integration automatically captures:

- **HTTP Routes** - API endpoints and their usage patterns
- **Database Operations** - SQL queries with table operations analysis
- **Service Dependencies** - HTTP client calls to external services
- **Performance Metrics** - Request durations, response codes, error rates
- **Service Architecture** - Automatically maps your service relationships

## Requirements

- Python 3.8+
- OpenTelemetry SDK (installed automatically with comprehend-telemetry)

## Framework Support

Works with any Python framework that supports OpenTelemetry auto-instrumentation:

- FastAPI
- Django
- Flask
- SQLAlchemy
- Requests
- HTTPx
- And more...

## Learn More

- Visit [comprehend.dev](https://comprehend.dev) for documentation and to get your ingestion token
- [OpenTelemetry Python Documentation](https://opentelemetry-python.readthedocs.io/)

## Development

See [DEVELOPMENT.md](DEVELOPMENT.md) for development setup and release instructions.
