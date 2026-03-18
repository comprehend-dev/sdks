package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	telemetry "github.com/comprehend-dev/sdks/telemetry-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
	"go.opentelemetry.io/otel/trace"
)

func main() {
	// Set up resource with service information
	res, err := resource.New(
		context.Background(),
		resource.WithAttributes(
			semconv.ServiceName("example-go-service"),
			semconv.ServiceNamespace("development"),
			semconv.DeploymentEnvironment("dev"),
		),
	)
	if err != nil {
		log.Fatalf("Failed to create resource: %v", err)
	}

	// Get SDK token from environment
	token := os.Getenv("COMPREHEND_SDK_TOKEN")
	if token == "" {
		log.Fatal("COMPREHEND_SDK_TOKEN environment variable is required")
	}

	// Create Comprehend.dev SDK
	comprehend := telemetry.NewComprehendSDK(
		"your-org", // Replace with your organization name
		token,
		telemetry.WithSDKDebug(), // Enable debug logging
	)

	// Create tracer provider
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithSpanProcessor(comprehend.SpanProcessor()),
	)

	// Set as global tracer provider
	otel.SetTracerProvider(tp)

	// Create tracer
	tracer := otel.Tracer("example-tracer")

	// Example: Create HTTP server with tracing
	http.HandleFunc("/users", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		// Create a span for this HTTP request
		ctx, span := tracer.Start(ctx, "GET /users",
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(
				semconv.HTTPMethod(r.Method),
				semconv.HTTPRoute("/users"),
				semconv.HTTPStatusCode(200),
			),
		)
		defer span.End()

		// Simulate some work
		time.Sleep(50 * time.Millisecond)

		// Example: Database query span
		simulateDatabaseQuery(ctx, tracer)

		// Example: HTTP client request span
		simulateHTTPClientRequest(ctx, tracer)

		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"users": []}`))
	})

	// Start HTTP server in a goroutine
	server := &http.Server{Addr: ":8080"}
	go func() {
		log.Println("Starting server on :8080")
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	// Wait for interrupt signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	<-sigChan

	log.Println("Shutting down...")

	// Shutdown HTTP server
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("Server shutdown error: %v", err)
	}

	// Shutdown tracer provider and SDK
	if err := tp.Shutdown(context.Background()); err != nil {
		log.Printf("Error shutting down tracer provider: %v", err)
	}
	if err := comprehend.Shutdown(context.Background()); err != nil {
		log.Printf("Error shutting down Comprehend SDK: %v", err)
	}

	log.Println("Goodbye!")
}

func simulateDatabaseQuery(ctx context.Context, tracer trace.Tracer) {
	ctx, span := tracer.Start(ctx, "SELECT * FROM users",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("db.system", "postgresql"),
			attribute.String("db.name", "myapp"),
			attribute.String("db.statement", "SELECT id, name, email FROM users WHERE active = true"),
			attribute.String("db.connection_string", "postgresql://user@localhost:5432/myapp"),
			attribute.String("net.peer.name", "localhost"),
			attribute.Int64("net.peer.port", 5432),
			attribute.Int64("db.response.returned_rows", 42),
		),
	)
	defer span.End()

	// Simulate query execution time
	time.Sleep(10 * time.Millisecond)
}

func simulateHTTPClientRequest(ctx context.Context, tracer trace.Tracer) {
	ctx, span := tracer.Start(ctx, "GET https://api.example.com/data",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.method", "GET"),
			attribute.String("http.url", "https://api.example.com/data"),
			attribute.Int64("http.status_code", 200),
			attribute.String("http.flavor", "1.1"),
		),
	)
	defer span.End()

	// Simulate HTTP request time
	time.Sleep(20 * time.Millisecond)
}
