package telemetry

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
)

// buildResourceMetrics constructs a metricdata.ResourceMetrics with the given metrics
func buildResourceMetrics(res *resource.Resource, metrics ...metricdata.Metrics) *metricdata.ResourceMetrics {
	return &metricdata.ResourceMetrics{
		Resource: res,
		ScopeMetrics: []metricdata.ScopeMetrics{
			{Metrics: metrics},
		},
	}
}

func gaugeInt64(name string, value int64, attrs ...attribute.KeyValue) metricdata.Metrics {
	set := attribute.NewSet(attrs...)
	return metricdata.Metrics{
		Name: name,
		Data: metricdata.Gauge[int64]{
			DataPoints: []metricdata.DataPoint[int64]{
				{Value: value, Time: time.Now(), Attributes: set},
			},
		},
	}
}

func gaugeFloat64(name string, value float64, attrs ...attribute.KeyValue) metricdata.Metrics {
	set := attribute.NewSet(attrs...)
	return metricdata.Metrics{
		Name: name,
		Data: metricdata.Gauge[float64]{
			DataPoints: []metricdata.DataPoint[float64]{
				{Value: value, Time: time.Now(), Attributes: set},
			},
		},
	}
}

func sumInt64(name string, value int64) metricdata.Metrics {
	set := attribute.NewSet()
	return metricdata.Metrics{
		Name: name,
		Data: metricdata.Sum[int64]{
			DataPoints: []metricdata.DataPoint[int64]{
				{Value: value, Time: time.Now(), Attributes: set},
			},
		},
	}
}

func histogram(name string) metricdata.Metrics {
	return metricdata.Metrics{
		Name: name,
		Data: metricdata.Histogram[float64]{},
	}
}

func svcResource(name string) *resource.Resource {
	res, _ := resource.New(context.Background(),
		resource.WithAttributes(
			semconv.ServiceName(name),
			semconv.ServiceNamespace("ns"),
			semconv.DeploymentEnvironment("prod"),
		),
	)
	return res
}

func TestMetricsExporter_ServiceSubject_CurrentSemconvEnvironment(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	subject := func(attrs ...attribute.KeyValue) string {
		return e.getServiceSubject(&metricdata.ResourceMetrics{Resource: resource.NewSchemaless(attrs...)})
	}
	older := subject(attribute.String("service.name", "my-svc"), attribute.String("service.namespace", "ns"),
		attribute.String("deployment.environment", "prod"))
	current := subject(attribute.String("service.name", "my-svc"), attribute.String("service.namespace", "ns"),
		attribute.String("deployment.environment.name", "prod"))
	if older == "" || current != older {
		t.Errorf("expected the same subject for both attribute names, got %q and %q", older, current)
	}
	if current == subject(attribute.String("service.name", "my-svc"), attribute.String("service.namespace", "ns")) {
		t.Error("expected the environment to be part of the subject")
	}
}

// --- Known gauge metrics ---

func TestMetricsExporter_KnownGauge_Goroutines(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	rm := buildResourceMetrics(svcResource("my-svc"),
		gaugeInt64("process.runtime.go.goroutines", 42),
	)
	if err := e.Export(context.Background(), rm); err != nil {
		t.Fatal(err)
	}
	drainMessages()

	if countTimeseries(conn) != 1 {
		t.Fatalf("expected 1 timeseries message, got %d", countTimeseries(conn))
	}
	msg := firstTimeseries(conn)
	if len(msg.Data) != 1 {
		t.Fatalf("expected 1 data point, got %d", len(msg.Data))
	}
	dp := msg.Data[0]
	if dp.Type != "process.runtime.go.goroutines" {
		t.Errorf("Type: got %q", dp.Type)
	}
	if dp.Value != 42 {
		t.Errorf("Value: got %f, want 42", dp.Value)
	}
	if dp.Subject == "" {
		t.Error("expected non-empty Subject (service hash)")
	}
}

func TestMetricsExporter_KnownGauge_Float64(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	rm := buildResourceMetrics(svcResource("my-svc"),
		gaugeFloat64("process.cpu.utilization", 0.75),
	)
	e.Export(context.Background(), rm)
	drainMessages()

	if countTimeseries(conn) != 1 {
		t.Fatalf("expected 1 timeseries, got %d", countTimeseries(conn))
	}
	msg := firstTimeseries(conn)
	if msg.Data[0].Value != 0.75 {
		t.Errorf("Value: got %f, want 0.75", msg.Data[0].Value)
	}
}

func TestMetricsExporter_KnownGauge_OtelSemconv(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	rm := buildResourceMetrics(svcResource("my-svc"),
		gaugeInt64("go.goroutine.count", 10),
		gaugeInt64("go.memory.used", 1024*1024),
	)
	e.Export(context.Background(), rm)
	drainMessages()

	if countTimeseries(conn) != 2 {
		t.Errorf("expected 2 timeseries messages, got %d", countTimeseries(conn))
	}
}

// --- Known cumulative metrics ---

func TestMetricsExporter_KnownCumulative(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	rm := buildResourceMetrics(svcResource("my-svc"),
		sumInt64("process.runtime.go.gc.count", 7),
	)
	e.Export(context.Background(), rm)
	drainMessages()

	if countCumulative(conn) != 1 {
		t.Fatalf("expected 1 cumulative message, got %d", countCumulative(conn))
	}
	msg := firstCumulative(conn)
	if msg.Data[0].Value != 7 {
		t.Errorf("Value: got %f, want 7", msg.Data[0].Value)
	}
	if msg.Data[0].Type != "process.runtime.go.gc.count" {
		t.Errorf("Type: got %q", msg.Data[0].Type)
	}
}

func TestMetricsExporter_KnownCumulative_ProcessCPUTime(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	rm := buildResourceMetrics(svcResource("my-svc"),
		sumInt64("process.cpu.time", 100),
	)
	e.Export(context.Background(), rm)
	drainMessages()

	if countCumulative(conn) != 1 {
		t.Errorf("expected 1 cumulative, got %d", countCumulative(conn))
	}
}

// --- Unknown metrics are skipped ---

func TestMetricsExporter_UnknownMetric_Skipped(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	rm := buildResourceMetrics(svcResource("my-svc"),
		gaugeInt64("my.custom.unknown.metric", 99),
	)
	e.Export(context.Background(), rm)
	drainMessages()

	if countTimeseries(conn) != 0 {
		t.Error("expected unknown metric to be skipped")
	}
	if countCumulative(conn) != 0 {
		t.Error("expected unknown metric to be skipped")
	}
}

// --- Histograms are skipped ---

func TestMetricsExporter_Histogram_Skipped(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	rm := buildResourceMetrics(svcResource("my-svc"),
		histogram("http.server.duration"),
	)
	e.Export(context.Background(), rm)
	drainMessages()

	if countTimeseries(conn) != 0 || countCumulative(conn) != 0 {
		t.Error("expected histogram to be skipped")
	}
}

// --- No service.name: skip all ---

func TestMetricsExporter_NoServiceName_KnownMetricSkipped(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	res, _ := resource.New(context.Background()) // no service.name
	rm := buildResourceMetrics(res,
		gaugeInt64("process.runtime.go.goroutines", 10),
	)
	e.Export(context.Background(), rm)
	drainMessages()

	if countTimeseries(conn) != 0 {
		t.Error("expected no timeseries when service.name is absent")
	}
}

// --- Service subject is consistent hash ---

func TestMetricsExporter_ServiceSubjectHash(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	res1 := svcResource("svc-a")
	res2 := svcResource("svc-b")

	rm1 := buildResourceMetrics(res1, gaugeInt64("process.runtime.go.goroutines", 1))
	rm2 := buildResourceMetrics(res2, gaugeInt64("process.runtime.go.goroutines", 2))

	e.Export(context.Background(), rm1)
	e.Export(context.Background(), rm2)
	drainMessages()

	subjects := map[string]bool{}
	for _, msg := range pendingWith[TimeSeriesMetricsMessage](conn, "timeseries") {
		for _, dp := range msg.Data {
			subjects[dp.Subject] = true
		}
	}

	if len(subjects) != 2 {
		t.Errorf("expected 2 distinct service subjects, got %d", len(subjects))
	}
}

// --- Custom timeseries metrics ---

func TestMetricsExporter_CustomTimeseries(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	e.UpdateCustomMetrics([]CustomMetricSpecification{
		{Type: "timeseries", ID: "my.request.rate", Subject: "custom-subject-hash"},
	})

	rm := buildResourceMetrics(svcResource("my-svc"),
		gaugeInt64("my.request.rate", 55),
	)
	e.Export(context.Background(), rm)
	drainMessages()

	if countTimeseries(conn) != 1 {
		t.Fatalf("expected 1 timeseries for custom metric, got %d", countTimeseries(conn))
	}
	msg := firstTimeseries(conn)
	if msg.Data[0].Subject != "custom-subject-hash" {
		t.Errorf("Subject: got %q, want custom-subject-hash", msg.Data[0].Subject)
	}
}

func TestMetricsExporter_CustomCumulative(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	e.UpdateCustomMetrics([]CustomMetricSpecification{
		{Type: "cumulative", ID: "my.request.count", Subject: "custom-subject-hash"},
	})

	rm := buildResourceMetrics(svcResource("my-svc"),
		sumInt64("my.request.count", 1000),
	)
	e.Export(context.Background(), rm)
	drainMessages()

	if countCumulative(conn) != 1 {
		t.Fatalf("expected 1 cumulative for custom metric, got %d", countCumulative(conn))
	}
	msg := firstCumulative(conn)
	if msg.Data[0].Subject != "custom-subject-hash" {
		t.Errorf("Subject: got %q", msg.Data[0].Subject)
	}
}

func TestMetricsExporter_CustomMetric_AttributeFiltering(t *testing.T) {
	conn := newTestConnection()
	defer conn.Close()
	e := newMetricsExporter(conn)

	e.UpdateCustomMetrics([]CustomMetricSpecification{
		{
			Type:       "timeseries",
			ID:         "my.metric",
			Subject:    "subj",
			Attributes: []string{"route"},
		},
	})

	set := attribute.NewSet(
		attribute.String("route", "/users"),
		attribute.String("method", "GET"),
	)
	rm := buildResourceMetrics(svcResource("my-svc"), metricdata.Metrics{
		Name: "my.metric",
		Data: metricdata.Gauge[int64]{
			DataPoints: []metricdata.DataPoint[int64]{
				{Value: 10, Time: time.Now(), Attributes: set},
			},
		},
	})
	e.Export(context.Background(), rm)
	drainMessages()

	msg := firstTimeseries(conn)
	if msg == nil {
		t.Fatal("expected timeseries message")
	}
	attrs := msg.Data[0].Attributes
	if _, ok := attrs["route"]; !ok {
		t.Error("expected route attribute to be included")
	}
	if _, ok := attrs["method"]; ok {
		t.Error("expected method attribute to be excluded by filter")
	}
}

// --- Temporality and Aggregation ---

func TestMetricsExporter_Temporality(t *testing.T) {
	e := newMetricsExporter(nil)
	if e.Temporality(0) != metricdata.CumulativeTemporality {
		t.Error("expected CumulativeTemporality")
	}
}

func TestMetricsExporter_ForceFlushAndShutdown(t *testing.T) {
	e := newMetricsExporter(nil)
	if err := e.ForceFlush(context.Background()); err != nil {
		t.Error(err)
	}
	if err := e.Shutdown(context.Background()); err != nil {
		t.Error(err)
	}
}
