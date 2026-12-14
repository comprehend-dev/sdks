# telemetry-go

OpenTelemetry integration for [comprehend.dev](https://comprehend.dev/) - automatically capture and analyze your Go application's architecture, performance, and runtime metrics.

## Table of Contents

- [Overview](#overview)
- [Choose Your Integration](#choose-your-integration)
- [SDK Integration](#sdk-integration)
- [Collector Exporter](#collector-exporter)
- [What It Captures](#what-it-captures)
- [Framework Support](#framework-support)
- [Development](#development)

## Overview

This package provides two ways to send telemetry data to comprehend.dev:

1. **SDK Integration** - Runs directly in your application process
2. **Collector Exporter** - Runs in the OpenTelemetry Collector for centralized processing

## Choose Your Integration

### Use SDK Integration when:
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

## SDK Integration

The SDK integration runs directly in your Go application.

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
    "time"

    telemetry "github.com/comprehend-dev/sdks/telemetry-go"
    "go.opentelemetry.io/otel"
    "go.opentelemetry.io/otel/sdk/resource"
    sdkmetric "go.opentelemetry.io/otel/sdk/metric"
    sdktrace "go.opentelemetry.io/otel/sdk/trace"
    semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
)

func main() {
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

    // Create comprehend.dev SDK
    comprehend := telemetry.NewComprehendSDK(
        "your-org",
        os.Getenv("COMPREHEND_SDK_TOKEN"),
        telemetry.WithSDKDebug(), // Optional: enable debug logging
    )

    // Create tracer provider
    tp := sdktrace.NewTracerProvider(
        sdktrace.WithResource(res),
        sdktrace.WithSpanProcessor(comprehend.SpanProcessor()),
    )
    otel.SetTracerProvider(tp)

    // Create metric provider with periodic export every 15 seconds
    mp := sdkmetric.NewMeterProvider(
        sdkmetric.WithResource(res),
        sdkmetric.WithReader(
            sdkmetric.NewPeriodicReader(
                comprehend.MetricsExporter(),
                sdkmetric.WithInterval(15*time.Second),
            ),
        ),
    )
    otel.SetMeterProvider(mp)

    // Your application code here
    // ...

    // Graceful shutdown
    sigChan := make(chan os.Signal, 1)
    signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
    <-sigChan

    log.Println("Shutting down...")
    tp.Shutdown(context.Background())
    mp.Shutdown(context.Background())
    comprehend.Shutdown(context.Background())
}
```

#### Adding to existing OpenTelemetry setup

If you already have OpenTelemetry configured:

```go
import telemetry "github.com/comprehend-dev/sdks/telemetry-go"

comprehend := telemetry.NewComprehendSDK(
    "your-org",
    os.Getenv("COMPREHEND_SDK_TOKEN"),
)

// Add span processor to your existing tracer provider
tp := sdktrace.NewTracerProvider(
    sdktrace.WithResource(res),
    sdktrace.WithSpanProcessor(comprehend.SpanProcessor()),
    // ... your other processors
)

// Add metrics exporter to your existing metric provider
mp := sdkmetric.NewMeterProvider(
    sdkmetric.WithResource(res),
    sdkmetric.WithReader(
        sdkmetric.NewPeriodicReader(comprehend.MetricsExporter()),
    ),
    // ... your other readers
)
```

### Configuration Options

```go
comprehend := telemetry.NewComprehendSDK(
    "your-org",
    os.Getenv("COMPREHEND_SDK_TOKEN"),
    telemetry.WithSDKDebug(),           // Enable debug logging (uses slog.Default())
    telemetry.WithSDKLogger(myLogger),  // Use custom slog.Logger
)
```

### Process and runtime metrics

To export Go runtime metrics (goroutine count, heap usage, GC stats, etc.), use
`go.opentelemetry.io/contrib/instrumentation/runtime`:

```bash
go get go.opentelemetry.io/contrib/instrumentation/runtime
```

```go
import "go.opentelemetry.io/contrib/instrumentation/runtime"

// After starting the MeterProvider:
if err := runtime.Start(runtime.WithMinimumReadMemStatsInterval(10 * time.Second)); err != nil {
    log.Fatal(err)
}
```

This produces metrics such as `process.runtime.go.goroutines`, `process.runtime.go.mem.heap_alloc`,
`process.runtime.go.gc.count`, and others that comprehend.dev will automatically forward.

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

    comprehendType, err := component.NewType(comprehendexporter.TypeStr)
    if err != nil {
        return factories, err
    }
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
  otlp:
    protocols:
      grpc:
        endpoint: 0.0.0.0:4317
      http:
        endpoint: 0.0.0.0:4318

processors:
  batch:
    timeout: 1s
    send_batch_size: 1024

exporters:
  comprehenddev:
    organization: "your-org"
    token: "${env:COMPREHEND_SDK_TOKEN}"

  debug:
    verbosity: detailed

service:
  pipelines:
    traces:
      receivers: [otlp]
      processors: [batch]
      exporters: [comprehenddev, debug]
    metrics:
      receivers: [otlp]
      processors: [batch]
      exporters: [comprehenddev]
```

### Run the Collector

```bash
export COMPREHEND_SDK_TOKEN="your-token-here"
./my-otel-collector --config=config.yaml
```

### Complete Working Example

A complete working example with a sample application can be found in the [test-ot-collector](https://github.com/comprehend-dev/sdks/tree/main/telemetry-go/test-ot-collector) directory.

---

## What It Captures

Both the SDK and Collector Exporter automatically capture:

### Service Discovery
- Service name, namespace, and environment
- Automatic hash-based deduplication
- Process context (resource attributes associated with each service)

### HTTP Observability
- **Server routes** - Method + route pattern (e.g., `GET /api/users/:id`)
- **Client requests** - Protocol, host, port
- Request/response metrics (status codes, sizes)
- Error tracking

### Database Observability
- **Connections** - Database system, host, port, database name
- **SQL queries** - Raw statement sent to server for analysis (SELECT, INSERT, UPDATE, DELETE, etc.)
- Query performance metrics (duration, returned rows, errors)

### Trace Spans
- Span identity (trace ID, span ID) and parent relationships
- All spans are reported regardless of type, enabling trace connectivity in the UI

### Runtime & Process Metrics

Both the SDK and Collector Exporter forward well-known runtime and process metrics. The Collector Exporter supports metrics from any language via OTLP — useful when you don't have a language-specific SDK.

**Gauge metrics forwarded:**
- `process.runtime.go.goroutines` - number of goroutines
- `process.runtime.go.mem.heap_alloc` - heap bytes allocated
- `process.runtime.go.mem.heap_sys` - heap bytes obtained from OS
- `go.goroutine.count`, `go.memory.used`, `go.memory.limit` (OTel semconv)
- `process.cpu.utilization`, `process.memory.usage`

**Cumulative metrics forwarded:**
- `process.runtime.go.gc.count` - GC cycles
- `go.memory.allocated`, `go.memory.allocations` (OTel semconv)
- `process.cpu.time`

For Go SDK users, enable runtime metrics with `go.opentelemetry.io/contrib/instrumentation/runtime`:

```go
import "go.opentelemetry.io/contrib/instrumentation/runtime"

if err := runtime.Start(runtime.WithMinimumReadMemStatsInterval(10 * time.Second)); err != nil {
    log.Fatal(err)
}
```

### Custom Metrics
Server-configured custom metric and span collection rules are automatically applied.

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

#### net/http

Wrap each route's handler with `otelhttp`, rather than the whole `ServeMux`, so that spans carry the
route (`http.route`): `otelhttp` reads it from the request's pattern, which the mux sets only once it
has matched a route. Wrap outgoing requests' transport to capture calls to other services.

```go
import (
    "net/http"

    "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func main() {
    // ... OpenTelemetry setup ...

    mux := http.NewServeMux()
    mux.Handle("GET /users/{id}", otelhttp.NewHandler(http.HandlerFunc(getUser), "GET /users/{id}"))

    // Outgoing requests
    client := &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}
    _ = client

    http.ListenAndServe(":8080", mux)
}

func getUser(w http.ResponseWriter, r *http.Request) {
    // Your handler code
}
```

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

#### Database with database/sql

Using [otelsql](https://github.com/XSAM/otelsql) to instrument `database/sql`. otelsql does not
identify the database by itself, so give it the database system (`db.system.name`) and name
(`db.namespace`), and the host and port from the DSN; comprehend.dev identifies each database by
these.

```go
import (
    "log"
    "os"

    "github.com/XSAM/otelsql"
    _ "github.com/lib/pq"
    "go.opentelemetry.io/otel/attribute"
)

func main() {
    // ... OpenTelemetry setup ...

    dsn := os.Getenv("DATABASE_URL")
    attrs := append(otelsql.AttributesFromDSN(dsn),
        attribute.String("db.system.name", "postgresql"),
        attribute.String("db.namespace", "mydb"),
    )
    db, err := otelsql.Open("postgres", dsn, otelsql.WithAttributes(attrs...))
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()

    // Use db as normal - queries will be automatically traced
}
```

Current otelsql releases need Go 1.25.

---

## Requirements

- Go 1.24+
- OpenTelemetry SDK for Go

---

## Configuration

### Environment Variables

Set your comprehend.dev SDK token as an environment variable:

```bash
export COMPREHEND_SDK_TOKEN=your-token-here
```

This token is used for both the SDK integration and the Collector Exporter.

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

- Visit [comprehend.dev](https://comprehend.dev/) for documentation and to get your SDK token
- [OpenTelemetry Go Documentation](https://opentelemetry.io/docs/languages/go/)
- [OpenTelemetry Collector Documentation](https://opentelemetry.io/docs/collector/)

---

## License

This SDK, including the Collector Exporter, is source available under the [Business Source License 1.1](LICENSE): you may read,
build, modify and redistribute it, and you may use it in production under the Additional Use Grant,
which covers everything except feeding collected data to a product or service competing with
comprehend.dev. Four years after a version is published, that version becomes available under the
Apache License, Version 2.0.

---

## Support

For questions or issues:
- File an issue on GitHub
- Contact support at support@comprehend.dev
