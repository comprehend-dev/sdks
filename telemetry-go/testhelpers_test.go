package telemetry

import (
	"context"
	"encoding/json"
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

// allPending is every queued message in the order a replay sends them.
func allPending(wsc *WebSocketConnection) [][]byte {
	return append(wsc.pendingObserved.snapshot(), wsc.pending.snapshot()...)
}

// pendingWith decodes the queued messages of one event into T, oldest first.
func pendingWith[T any](wsc *WebSocketConnection, event string) []*T {
	var result []*T
	for _, data := range allPending(wsc) {
		var head struct {
			Event string `json:"event"`
		}
		if json.Unmarshal(data, &head) != nil || head.Event != event {
			continue
		}
		m := new(T)
		if json.Unmarshal(data, m) == nil {
			result = append(result, m)
		}
	}
	return result
}

func first[T any](messages []*T) *T {
	if len(messages) == 0 {
		return nil
	}
	return messages[0]
}

// getObservedEntity returns a queued entity or interaction message by hash, as its own type
func getObservedEntity(wsc *WebSocketConnection, hash string) interface{} {
	for _, data := range wsc.pendingObserved.snapshot() {
		var head struct {
			Event string `json:"event"`
			Type  string `json:"type"`
			Hash  string `json:"hash"`
		}
		if json.Unmarshal(data, &head) != nil || head.Hash != hash {
			continue
		}
		var m interface{}
		switch head.Type {
		case "service":
			m = &NewObservedServiceMessage{}
		case "http-route":
			m = &NewObservedHttpRouteMessage{}
		case "database":
			m = &NewObservedDatabaseMessage{}
		case "http-service":
			m = &NewObservedHttpServiceMessage{}
		case "http-request":
			m = &NewObservedHttpRequestMessage{}
		case "db-connection":
			m = &NewObservedDatabaseConnectionMessage{}
		default:
			return nil
		}
		if json.Unmarshal(data, m) != nil {
			return nil
		}
		return m
	}
	return nil
}

// pendingObservations decodes the queued ObservationMessages, each observation as its own type.
func pendingObservations(wsc *WebSocketConnection) []*ObservationMessage {
	messages := pendingWith[ObservationMessage](wsc, "observations")
	for _, m := range messages {
		for i, o := range m.Observations {
			data, _ := json.Marshal(o)
			var head struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(data, &head)
			var typed interface{}
			switch head.Type {
			case "http-server":
				typed = &HttpServerObservation{}
			case "http-client":
				typed = &HttpClientObservation{}
			case "custom":
				typed = &CustomObservation{}
			default:
				continue
			}
			if json.Unmarshal(data, typed) == nil {
				m.Observations[i] = typed
			}
		}
	}
	return messages
}

func countObservations(wsc *WebSocketConnection) int {
	return len(pendingObservations(wsc))
}

// getObservation returns a queued ObservationMessage by seq
func getObservation(wsc *WebSocketConnection, seq int) *ObservationMessage {
	for _, m := range pendingObservations(wsc) {
		if m.Seq == seq {
			return m
		}
	}
	return nil
}

func firstObservation(wsc *WebSocketConnection) *ObservationMessage {
	return first(pendingObservations(wsc))
}

func countTraceSpans(wsc *WebSocketConnection) int {
	return len(pendingWith[TraceSpansMessage](wsc, "tracespans"))
}

func countDbQueries(wsc *WebSocketConnection) int {
	return len(pendingWith[DatabaseQueryMessage](wsc, "db-query"))
}

func firstDbQuery(wsc *WebSocketConnection) *DatabaseQueryMessage {
	return first(pendingWith[DatabaseQueryMessage](wsc, "db-query"))
}

func countTimeseries(wsc *WebSocketConnection) int {
	return len(pendingWith[TimeSeriesMetricsMessage](wsc, "timeseries"))
}

func firstTimeseries(wsc *WebSocketConnection) *TimeSeriesMetricsMessage {
	return first(pendingWith[TimeSeriesMetricsMessage](wsc, "timeseries"))
}

func countCumulative(wsc *WebSocketConnection) int {
	return len(pendingWith[CumulativeMetricsMessage](wsc, "cumulative"))
}

func firstCumulative(wsc *WebSocketConnection) *CumulativeMetricsMessage {
	return first(pendingWith[CumulativeMetricsMessage](wsc, "cumulative"))
}
