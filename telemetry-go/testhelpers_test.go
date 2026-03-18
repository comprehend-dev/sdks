package telemetry

import (
	"context"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
	"go.opentelemetry.io/otel/trace"
)

// captureProcessor captures spans for inspection in tests
type captureProcessor struct {
	mu    sync.Mutex
	spans []sdktrace.ReadOnlySpan
}

func (c *captureProcessor) OnStart(_ context.Context, _ sdktrace.ReadWriteSpan) {}
func (c *captureProcessor) OnEnd(s sdktrace.ReadOnlySpan) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.spans = append(c.spans, s)
}
func (c *captureProcessor) Shutdown(_ context.Context) error   { return nil }
func (c *captureProcessor) ForceFlush(_ context.Context) error { return nil }

func (c *captureProcessor) last() sdktrace.ReadOnlySpan {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.spans) == 0 {
		return nil
	}
	return c.spans[len(c.spans)-1]
}

// testResource creates a resource with the given service name/namespace/environment
func testResource(name, namespace, env string) *resource.Resource {
	res, _ := resource.New(context.Background(),
		resource.WithAttributes(
			semconv.ServiceName(name),
			semconv.ServiceNamespace(namespace),
			semconv.DeploymentEnvironment(env),
		),
	)
	return res
}

// newTestTP creates a TracerProvider with both a capture processor and the given processor
func newTestTP(res *resource.Resource, extra ...sdktrace.SpanProcessor) (*sdktrace.TracerProvider, *captureProcessor) {
	cap := &captureProcessor{}
	processors := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSpanProcessor(cap),
	}
	for _, p := range extra {
		processors = append(processors, sdktrace.WithSpanProcessor(p))
	}
	tp := sdktrace.NewTracerProvider(processors...)
	return tp, cap
}

// makeSpan creates and ends a span, returning it via the captureProcessor
func makeSpan(tp *sdktrace.TracerProvider, cap *captureProcessor, name string, kind trace.SpanKind, attrs ...attribute.KeyValue) sdktrace.ReadOnlySpan {
	tracer := tp.Tracer("test")
	_, span := tracer.Start(context.Background(), name, trace.WithSpanKind(kind), trace.WithAttributes(attrs...))
	// Set a non-zero duration
	time.Sleep(time.Millisecond)
	span.End()
	// Wait briefly for OnEnd
	time.Sleep(5 * time.Millisecond)
	return cap.last()
}

// makeChildSpan creates a child span
func makeChildSpan(tp *sdktrace.TracerProvider, cap *captureProcessor, parentCtx context.Context, name string, kind trace.SpanKind, attrs ...attribute.KeyValue) (sdktrace.ReadOnlySpan, context.Context) {
	tracer := tp.Tracer("test")
	ctx, span := tracer.Start(parentCtx, name, trace.WithSpanKind(kind), trace.WithAttributes(attrs...))
	time.Sleep(time.Millisecond)
	span.End()
	time.Sleep(5 * time.Millisecond)
	return cap.last(), ctx
}

// makeSpanWithError creates a span with an exception event
func makeSpanWithError(tp *sdktrace.TracerProvider, cap *captureProcessor, name string, kind trace.SpanKind, errMsg, errType, stack string, attrs ...attribute.KeyValue) sdktrace.ReadOnlySpan {
	tracer := tp.Tracer("test")
	_, span := tracer.Start(context.Background(), name, trace.WithSpanKind(kind), trace.WithAttributes(attrs...))
	span.SetStatus(codes.Error, errMsg)
	span.AddEvent("exception", trace.WithAttributes(
		attribute.String("exception.message", errMsg),
		attribute.String("exception.type", errType),
		attribute.String("exception.stacktrace", stack),
	))
	time.Sleep(time.Millisecond)
	span.End()
	time.Sleep(5 * time.Millisecond)
	return cap.last()
}

// newTestConnection creates a WebSocketConnection for testing (won't actually connect)
func newTestConnection() *WebSocketConnection {
	return NewWebSocketConnection("test-org", "test-token", WebSocketConnectionOptions{})
}

// drainMessages waits for queued messages to be processed by the messageSender goroutine
func drainMessages() {
	time.Sleep(50 * time.Millisecond)
}

// getObservedEntity returns a queued entity message by hash
func getObservedEntity(wsc *WebSocketConnection, hash string) interface{} {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	return wsc.unacknowledgedObserved[hash]
}

// countObservations returns the number of queued observation messages
func countObservations(wsc *WebSocketConnection) int {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	return len(wsc.unacknowledgedObservations)
}

// getObservation returns a queued ObservationMessage by seq
func getObservation(wsc *WebSocketConnection, seq int) *ObservationMessage {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	if m, ok := wsc.unacknowledgedObservations[seq]; ok {
		return m.(*ObservationMessage)
	}
	return nil
}

// firstObservation returns the first queued ObservationMessage
func firstObservation(wsc *WebSocketConnection) *ObservationMessage {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	for _, m := range wsc.unacknowledgedObservations {
		return m.(*ObservationMessage)
	}
	return nil
}

// countTraceSpans returns the number of queued TraceSpansMessages
func countTraceSpans(wsc *WebSocketConnection) int {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	return len(wsc.unacknowledgedTraceSpans)
}

// countDbQueries returns the number of queued DatabaseQueryMessages
func countDbQueries(wsc *WebSocketConnection) int {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	return len(wsc.unacknowledgedDbQueries)
}

// firstDbQuery returns the first queued DatabaseQueryMessage
func firstDbQuery(wsc *WebSocketConnection) *DatabaseQueryMessage {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	for _, m := range wsc.unacknowledgedDbQueries {
		return m.(*DatabaseQueryMessage)
	}
	return nil
}

// countTimeseries returns the number of queued TimeSeriesMetricsMessages
func countTimeseries(wsc *WebSocketConnection) int {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	return len(wsc.unacknowledgedTimeseries)
}

// firstTimeseries returns the first queued TimeSeriesMetricsMessage
func firstTimeseries(wsc *WebSocketConnection) *TimeSeriesMetricsMessage {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	for _, m := range wsc.unacknowledgedTimeseries {
		return m.(*TimeSeriesMetricsMessage)
	}
	return nil
}

// countCumulative returns the number of queued CumulativeMetricsMessages
func countCumulative(wsc *WebSocketConnection) int {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	return len(wsc.unacknowledgedCumulative)
}

// firstCumulative returns the first queued CumulativeMetricsMessage
func firstCumulative(wsc *WebSocketConnection) *CumulativeMetricsMessage {
	wsc.mu.RLock()
	defer wsc.mu.RUnlock()
	for _, m := range wsc.unacknowledgedCumulative {
		return m.(*CumulativeMetricsMessage)
	}
	return nil
}
