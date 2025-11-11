# telemetry-go

OpenTelemetry integration for [comprehend.dev](https://comprehend.dev) - automatically capture and analyze your Go application's architecture and performance.

## Table of Contents

- [Overview](#overview)
- [Choose Your Integration](#choose-your-integration)
- [SDK SpanProcessor](#sdk-spanprocessor)
- [Collector Exporter](#collector-exporter)
- [What It Captures](#what-it-captures)
- [Framework Support](#framework-support)
- [Development](#development)

## Overview

This package provides two ways to send telemetry data to comprehend.dev:

1. **SDK SpanProcessor** - Runs directly in your application process
2. **Collector Exporter** - Runs in the OpenTelemetry Collector for centralized processing

## Choose Your Integration

### Use SDK SpanProcessor when:
- ✅ You have a simple single-service application
- ✅ You want minimal infrastructure and setup
- ✅ You prefer in-process telemetry
- ✅ Direct connection to comprehend.dev is acceptable

### Use Collector Exporter when:
- ✅ You have multiple services/microservices
- ✅ You want centralized telemetry processing
- ✅ You need to reduce application overhead
- ✅ You're already using the OpenTelemetry Collector
- ✅ You need data transformation/filtering before sending
- ✅ You want to fan-out telemetry to multiple backends

---

## SDK SpanProcessor

The SDK SpanProcessor integrates directly into your Go application.

### Installation

```bash
go get github.com/comprehend-dev/sdks/telemetry-go
```

### Quick Start

#### Starting from scratch

If you don't have OpenTelemetry set up yet:

```go
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	telemetry "github.com/comprehend-dev/sdks/telemetry-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
)

func main() {
	// Set up resource with service information
	res, err := resource.New(
		context.Background(),
		resource.WithAttributes(
			semconv.ServiceName("my-go-service"),
			semconv.ServiceNamespace("production"),
			semconv.DeploymentEnvironment("prod"),
		),
	)
	if err != nil {
		log.Fatal(err)
	}

	// Create comprehend.dev span processor
	processor := telemetry.NewProcessor(
		"your-org", // Your organization name
		os.Getenv("COMPREHEND_INGESTION_TOKEN"),
		telemetry.WithDebug(), // Optional: enable debug logging
	)

	// Create tracer provider
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithSpanProcessor(processor),
	)

	// Set as global tracer provider
	otel.SetTracerProvider(tp)

	// Your application code here
	// ...

	// Graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	<-sigChan

	log.Println("Shutting down...")
	if err := tp.Shutdown(context.Background()); err != nil {
		log.Printf("Error shutting down tracer provider: %v", err)
	}
}
```

#### Adding to existing OpenTelemetry setup

If you already have OpenTelemetry configured:

```go
import telemetry "github.com/comprehend-dev/sdks/telemetry-go"

// Create the processor
processor := telemetry.NewProcessor(
	"your-org",
	os.Getenv("COMPREHEND_INGESTION_TOKEN"),
)

// Add to your existing tracer provider
tp := sdktrace.NewTracerProvider(
	sdktrace.WithResource(res),
	sdktrace.WithSpanProcessor(processor),
	// ... your other processors
)
```

### Configuration Options

```go
processor := telemetry.NewProcessor(
	"your-org",
	os.Getenv("COMPREHEND_INGESTION_TOKEN"),
	telemetry.WithDebug(),           // Enable debug logging
	telemetry.WithLogger(myLogger),  // Use custom slog.Logger
)
```

---

## Collector Exporter

The Collector Exporter runs in the OpenTelemetry Collector for centralized telemetry processing.

### Architecture

```
┌─────────────┐     ┌─────────────┐     ┌──────────────┐     ┌──────────────┐
│ Go App      │────▶│             │     │              │     │              │
├─────────────┤OTLP │             │     │              │     │              │
│ Node.js App │────▶│  Collector  │────▶│ comprehend   │────▶│ comprehend   │
├─────────────┤     │             │     │ Exporter     │     │ .dev         │
│ Python App  │────▶│             │     │              │     │              │
└─────────────┘     └─────────────┘     └──────────────┘     └──────────────┘
```

### Option 1: Add to Existing Collector

If you already have a custom OpenTelemetry Collector, add the comprehend.dev exporter to your existing `main.go`:

```go
import (
	comprehendexporter "github.com/comprehend-dev/sdks/telemetry-go/collector"
)

func components() (otelcol.Factories, error) {
	// ... your existing factory setup ...

	// Create type for comprehend.dev exporter
	comprehendType, err := component.NewType(comprehendexporter.TypeStr)
	if err != nil {
		return factories, err
	}

	// Add to your exporters map
	factories.Exporters[comprehendType] = comprehendexporter.NewFactory()

	return factories, nil
}
```

Then rebuild your collector:

```bash
go get github.com/comprehend-dev/sdks/telemetry-go
go mod tidy
go build
```

### Option 2: Create New Collector from Scratch

To build a new custom collector with the comprehend.dev exporter:

#### 1. Create a new directory

```bash
mkdir my-otel-collector
cd my-otel-collector
```

#### 2. Initialize Go module

```bash
go mod init my-otel-collector
```

#### 3. Create main.go

```go
package main

import (
	"log"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/confmap/provider/envprovider"
	"go.opentelemetry.io/collector/confmap/provider/fileprovider"
	"go.opentelemetry.io/collector/connector"
	"go.opentelemetry.io/collector/exporter"
	"go.opentelemetry.io/collector/exporter/debugexporter"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/otelcol"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/batchprocessor"
	"go.opentelemetry.io/collector/receiver"
	"go.opentelemetry.io/collector/receiver/otlpreceiver"

	comprehendexporter "github.com/comprehend-dev/sdks/telemetry-go/collector"
)

func main() {
	factories, err := components()
	if err != nil {
		log.Fatalf("failed to build components: %v", err)
	}

	info := component.BuildInfo{
		Command:     "my-otel-collector",
		Description: "Custom OpenTelemetry Collector with comprehend.dev exporter",
		Version:     "1.0.0",
	}

	settings := otelcol.CollectorSettings{
		BuildInfo: info,
		Factories: func() (otelcol.Factories, error) {
			return factories, nil
		},
		ConfigProviderSettings: otelcol.ConfigProviderSettings{
			ResolverSettings: confmap.ResolverSettings{
				URIs:          []string{"file:config.yaml"},
				DefaultScheme: "file",
				ProviderFactories: []confmap.ProviderFactory{
					fileprovider.NewFactory(),
					envprovider.NewFactory(),
				},
			},
		},
	}

	if err := run(settings); err != nil {
		log.Fatal(err)
	}
}

func components() (otelcol.Factories, error) {
	var err error
	factories := otelcol.Factories{}

	// Create component types
	otlpType, err := component.NewType("otlp")
	if err != nil {
		return factories, err
	}

	batchType, err := component.NewType("batch")
	if err != nil {
		return factories, err
	}

	debugType, err := component.NewType("debug")
	if err != nil {
		return factories, err
	}

	comprehendType, err := component.NewType(comprehendexporter.TypeStr)
	if err != nil {
		return factories, err
	}

	// Register component factories
	factories.Receivers = map[component.Type]receiver.Factory{
		otlpType: otlpreceiver.NewFactory(),
	}

	factories.Processors = map[component.Type]processor.Factory{
		batchType: batchprocessor.NewFactory(),
	}

	factories.Exporters = map[component.Type]exporter.Factory{
		debugType:      debugexporter.NewFactory(),
		comprehendType: comprehendexporter.NewFactory(),
	}

	factories.Extensions = make(map[component.Type]extension.Factory)
	factories.Connectors = make(map[component.Type]connector.Factory)

	return factories, nil
}

func run(params otelcol.CollectorSettings) error {
	cmd := otelcol.NewCommand(params)
	return cmd.Execute()
}
```

**Note:** This example includes only the essential components (OTLP receiver, batch processor, debug and comprehend.dev exporters). Add additional components as needed for your use case.

#### 4. Install dependencies and build

```bash
go get github.com/comprehend-dev/sdks/telemetry-go
go mod tidy
go build -o my-otel-collector
```

### Collector Configuration

Create a `config.yaml` file:

```yaml
receivers:
  # OTLP receiver for receiving traces from applications
  otlp:
    protocols:
      grpc:
        endpoint: 0.0.0.0:4317
      http:
        endpoint: 0.0.0.0:4318

processors:
  # Batch processor to reduce number of outgoing requests
  batch:
    timeout: 1s
    send_batch_size: 1024

exporters:
  # comprehend.dev exporter
  comprehenddev:
    organization: "your-org"
    token: "${env:COMPREHEND_TOKEN}"

  # Optional: Debug exporter for debugging (logs to console)
  debug:
    verbosity: detailed

service:
  pipelines:
    traces:
      receivers: [otlp]
      processors: [batch]
      exporters: [comprehenddev, debug]
```

**Note:** The `${env:COMPREHEND_TOKEN}` syntax requires the `envprovider` to be registered in your collector's main.go (as shown in the example above).

### Run the Collector

```bash
export COMPREHEND_TOKEN="your-token-here"
./my-otel-collector --config=config.yaml
```

### Complete Working Example

A complete working example with a sample application can be found in the [test-ot-collector](https://github.com/comprehend-dev/sdks/tree/main/telemetry-go/test-ot-collector) directory of this repository. It includes:

- Custom collector with comprehend.dev exporter
- Sample Go application that sends traces
- Full configuration and documentation
- Helper scripts for easy setup

The example demonstrates capturing:
- HTTP server requests (GET /users, GET /products, POST /orders)
- Database operations (SQLite, PostgreSQL, MySQL)
- External HTTP calls
- All traces sent through the collector to comprehend.dev

### Sending Data to the Collector

Configure your applications to send telemetry to the collector:

#### Go Application

```go
import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

exporter, _ := otlptracegrpc.New(
	context.Background(),
	otlptracegrpc.WithEndpoint("localhost:4317"),
	otlptracegrpc.WithInsecure(),
)

tp := sdktrace.NewTracerProvider(
	sdktrace.WithBatcher(exporter),
)
otel.SetTracerProvider(tp)
```

#### Node.js Application

```javascript
const { NodeSDK } = require('@opentelemetry/sdk-node');
const { OTLPTraceExporter } = require('@opentelemetry/exporter-trace-otlp-grpc');

const sdk = new NodeSDK({
  traceExporter: new OTLPTraceExporter({
    url: 'http://localhost:4317',
  }),
});

sdk.start();
```

#### Python Application

```python
from opentelemetry import trace
from opentelemetry.exporter.otlp.proto.grpc.trace_exporter import OTLPSpanExporter
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor

trace.set_tracer_provider(TracerProvider())
otlp_exporter = OTLPSpanExporter(endpoint="localhost:4317", insecure=True)
trace.get_tracer_provider().add_span_processor(
    BatchSpanProcessor(otlp_exporter)
)
```

---

## What It Captures

Both the SDK SpanProcessor and Collector Exporter automatically capture:

### Service Discovery
- Service name, namespace, and environment
- Automatic hash-based deduplication

### HTTP Observability
- **Server routes** - Method + route pattern (e.g., `GET /api/users/:id`)
- **Client requests** - Protocol, host, port
- Request/response metrics (status codes, sizes)
- Error tracking

### Database Observability
- **Connections** - Database system, host, port, database name
- **SQL queries** - Automatic analysis and normalization
- **Table operations** - Detects SELECT, INSERT, UPDATE, DELETE
- Query performance metrics

### SQL Query Analysis

The SDK includes sophisticated SQL analysis:

- **Query normalization** - Reduces cardinality for better grouping
- **IN clause collapse** - `IN (1,2,3)` → `IN (?)`
- **VALUES collapse** - Multiple value tuples collapsed to single placeholder
- **CTE detection** - Identifies and excludes Common Table Expressions
- **JOIN analysis** - Tracks tables involved in joins
- **Quoted identifier handling** - Supports double quotes, backticks, and brackets

**Example:**
```sql
-- Original query
INSERT INTO users (name, email) VALUES ('Alice', 'a@ex.com'), ('Bob', 'b@ex.com');

-- Normalized for grouping
INSERT INTO users (name, email) VALUES (?, ?);
```

---

## Framework Support

Works with any framework that supports OpenTelemetry instrumentation:

### HTTP Frameworks
- net/http (standard library)
- Gin
- Echo
- Chi
- Fiber
- Gorilla Mux

### Database Drivers
- database/sql (PostgreSQL, MySQL, SQLite, etc.)
- pgx (PostgreSQL)
- GORM
- sqlx

### Examples

#### Gin Web Framework

```go
import (
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"github.com/gin-gonic/gin"
)

func main() {
	// ... OpenTelemetry setup ...

	r := gin.Default()
	r.Use(otelgin.Middleware("my-service"))

	r.GET("/users", func(c *gin.Context) {
		// Your handler code
	})

	r.Run(":8080")
}
```

#### Database with sqlx

```go
import (
	"go.opentelemetry.io/contrib/instrumentation/database/sql/otelsql"
	_ "github.com/lib/pq"
)

func main() {
	// ... OpenTelemetry setup ...

	db, err := otelsql.Open("postgres", "postgres://user:pass@localhost/dbname")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	// Use db as normal - queries will be automatically traced
}
```

---

## Requirements

- Go 1.23+
- OpenTelemetry SDK for Go

---

## Configuration

### Environment Variables

Set your comprehend.dev ingestion token as an environment variable:

**For SDK SpanProcessor:**
```bash
export COMPREHEND_INGESTION_TOKEN=your-ingestion-token-here
```

**For Collector Exporter:**
```bash
export COMPREHEND_TOKEN=your-ingestion-token-here
```

**Production Note:** In production, store tokens in a secure secret management system (AWS Secrets Manager, HashiCorp Vault, Azure Key Vault, Kubernetes Secrets, etc.) and inject through your orchestrator's configuration.

---

## Development

See [DEVELOPMENT.md](DEVELOPMENT.md) for development setup, testing instructions, and release procedures.

### Running Tests

```bash
go test ./...
```

### Test Coverage

```bash
go test -cover ./...
```

---

## Learn More

- Visit [comprehend.dev](https://comprehend.dev) for documentation and to get your ingestion token
- [OpenTelemetry Go Documentation](https://opentelemetry.io/docs/languages/go/)
- [OpenTelemetry Collector Documentation](https://opentelemetry.io/docs/collector/)

---

## Support

For questions or issues:
- File an issue on GitHub
- Contact support at support@comprehend.dev
