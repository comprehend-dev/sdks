package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
	"go.opentelemetry.io/otel/trace"
)

func main() {
	// Set up OpenTelemetry
	ctx := context.Background()

	// Create OTLP exporter
	exporter, err := otlptracegrpc.New(
		ctx,
		otlptracegrpc.WithEndpoint("localhost:4317"),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		log.Fatalf("failed to create exporter: %v", err)
	}

	// Create resource
	res, err := resource.New(
		ctx,
		resource.WithAttributes(
			semconv.ServiceName("sample-go-app"),
			semconv.ServiceNamespace("test"),
			semconv.DeploymentEnvironment("development"),
		),
	)
	if err != nil {
		log.Fatalf("failed to create resource: %v", err)
	}

	// Create tracer provider
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)

	log.Println("Starting sample application...")
	log.Println("Tracer provider configured to send to localhost:4317")

	// Set up HTTP server with instrumentation
	http.Handle("/users", otelhttp.NewHandler(http.HandlerFunc(handleUsers), "GET /users"))
	http.Handle("/products", otelhttp.NewHandler(http.HandlerFunc(handleProducts), "GET /products"))
	http.Handle("/orders", otelhttp.NewHandler(http.HandlerFunc(handleOrders), "POST /orders"))

	// Start HTTP server in background
	go func() {
		log.Println("HTTP server listening on :8081")
		if err := http.ListenAndServe(":8081", nil); err != nil {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	// Wait for server to start
	time.Sleep(time.Second)

	// Generate some test traffic
	generateTestTraffic(ctx)

	// Graceful shutdown
	log.Println("Shutting down...")
	if err := tp.Shutdown(ctx); err != nil {
		log.Printf("Error shutting down tracer provider: %v", err)
	}
}

func handleUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tracer := otel.Tracer("sample-go-app")

	// Create span for database operation
	ctx, span := tracer.Start(ctx, "query users",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("db.system", "sqlite"),
			attribute.String("db.name", "testdb"),
			attribute.String("db.statement", "SELECT id, name, email FROM users WHERE active = ?"),
			attribute.String("db.operation", "SELECT"),
		),
	)
	defer span.End()

	// Simulate database query
	time.Sleep(10 * time.Millisecond)

	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "Users: [{id:1,name:\"Alice\"}, {id:2,name:\"Bob\"}]")
}

func handleProducts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tracer := otel.Tracer("sample-go-app")

	// Simulate database query
	ctx, span := tracer.Start(ctx, "query products",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("db.system", "postgresql"),
			attribute.String("db.name", "products_db"),
			attribute.String("db.connection_string", "postgresql://user@localhost:5432/products_db"),
			attribute.String("net.peer.name", "localhost"),
			attribute.Int64("net.peer.port", 5432),
			attribute.String("db.statement", "SELECT * FROM products WHERE category IN (?, ?, ?)"),
		),
	)
	time.Sleep(15 * time.Millisecond)
	span.End()

	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "Products: [{id:1,name:\"Widget\"}, {id:2,name:\"Gadget\"}]")
}

func handleOrders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tracer := otel.Tracer("sample-go-app")

	// Simulate database insert
	ctx, span := tracer.Start(ctx, "create order",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("db.system", "mysql"),
			attribute.String("db.name", "orders"),
			attribute.String("db.connection_string", "mysql://user@localhost:3306/orders"),
			attribute.String("db.statement", "INSERT INTO orders (user_id, product_id, quantity, price) VALUES (?, ?, ?, ?), (?, ?, ?, ?)"),
		),
	)
	time.Sleep(20 * time.Millisecond)
	span.End()

	// Make external HTTP call
	ctx, span2 := tracer.Start(ctx, "notify payment service",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.method", "POST"),
			attribute.String("http.url", "https://payment.example.com/api/v1/charge"),
			attribute.String("http.target", "/api/v1/charge"),
		),
	)
	time.Sleep(30 * time.Millisecond)
	span2.SetAttributes(attribute.Int64("http.status_code", 200))
	span2.End()

	w.WriteHeader(http.StatusCreated)
	fmt.Fprintf(w, "Order created: {id:123}")
}

func generateTestTraffic(ctx context.Context) {
	log.Println("Generating test traffic...")

	client := &http.Client{Timeout: 5 * time.Second}

	urls := []string{
		"http://localhost:8081/users",
		"http://localhost:8081/products",
		"http://localhost:8081/orders",
	}

	for i := 0; i < 5; i++ {
		for _, url := range urls {
			method := "GET"
			if url == "http://localhost:8081/orders" {
				method = "POST"
			}

			req, _ := http.NewRequest(method, url, nil)
			resp, err := client.Do(req)
			if err != nil {
				log.Printf("Request to %s failed: %v", url, err)
				continue
			}
			resp.Body.Close()
			log.Printf("Request to %s: %d", url, resp.StatusCode)
		}
		time.Sleep(500 * time.Millisecond)
	}

	log.Println("Test traffic generation complete!")
}
