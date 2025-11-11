# telemetry-go

OpenTelemetry integration for [comprehend.dev](https://comprehend.dev) - automatically capture and analyze your Go application's architecture and performance.

## Installation

```bash
go get github.com/comprehend-dev/sdks/telemetry-go
```

## Quick Start

### Starting from scratch

If you don't have OpenTelemetry set up yet, here's a complete setup:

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

	// Create Comprehend.dev span processor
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

### Adding to existing OpenTelemetry setup

If you already have OpenTelemetry configured, simply add the Comprehend.dev processor to your existing span processors:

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

## Configuration

Set your comprehend.dev ingestion token as an environment variable:

```bash
export COMPREHEND_INGESTION_TOKEN=your-ingestion-token-here
```

**Note:** In production environments, the token should be stored in a secure secret management system (such as AWS Secrets Manager, HashiCorp Vault, Azure Key Vault, Kubernetes Secrets, or your cloud provider's secret management service) and injected into the environment through your container orchestrator's workload definition or service configuration.

### Configuration Options

The processor supports functional options for configuration:

```go
processor := telemetry.NewProcessor(
	"your-org",
	os.Getenv("COMPREHEND_INGESTION_TOKEN"),
	telemetry.WithDebug(),           // Enable debug logging
	telemetry.WithLogger(myLogger),  // Use custom slog.Logger
)
```

## What it captures

This integration automatically captures:

- **HTTP Routes** - API endpoints and their usage patterns
- **Database Operations** - SQL queries with table operations analysis
- **Service Dependencies** - HTTP client calls to external services
- **Performance Metrics** - Request durations, response codes, error rates
- **Service Architecture** - Automatically maps your service relationships

## Requirements

- Go 1.23+
- OpenTelemetry SDK for Go

## Framework Support

Works with any Go framework that supports OpenTelemetry instrumentation:

- **HTTP Frameworks:**
  - net/http (standard library)
  - Gin
  - Echo
  - Chi
  - Fiber
  - Gorilla Mux

- **Database Drivers:**
  - database/sql (PostgreSQL, MySQL, SQLite, etc.)
  - pgx (PostgreSQL)
  - GORM
  - sqlx

## Example with Popular Frameworks

### Gin Web Framework

```go
import (
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"github.com/gin-gonic/gin"
)

func main() {
	// ... OpenTelemetry setup with Comprehend.dev processor ...

	r := gin.Default()
	r.Use(otelgin.Middleware("my-service"))

	r.GET("/users", func(c *gin.Context) {
		// Your handler code
	})

	r.Run(":8080")
}
```

### Database with sqlx

```go
import (
	"go.opentelemetry.io/contrib/instrumentation/database/sql/otelsql"
	_ "github.com/lib/pq"
)

func main() {
	// ... OpenTelemetry setup with Comprehend.dev processor ...

	db, err := otelsql.Open("postgres", "postgres://user:pass@localhost/dbname")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	// Use db as normal - queries will be automatically traced
}
```

## Learn More

- Visit [comprehend.dev](https://comprehend.dev) for documentation and to get your ingestion token
- [OpenTelemetry Go Documentation](https://opentelemetry.io/docs/languages/go/)

## Development

See [DEVELOPMENT.md](DEVELOPMENT.md) for development setup and testing instructions.

## License

[Your License Here]
