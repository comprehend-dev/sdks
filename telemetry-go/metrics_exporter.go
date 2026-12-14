package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/comprehend-dev/sdks/telemetry-go/internal/otelattrs"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// KnownGaugeMetrics lists well-known runtime/process metric names to forward as
// timeseries (gauge) metrics. Exported so the collector plugin can reuse the same list.
// Sources:
//   - go.opentelemetry.io/contrib/instrumentation/runtime (process.runtime.go.*)
//   - OTel semantic conventions: go.* (newer runtime metrics)
//   - OTel semantic conventions: process metrics
var KnownGaugeMetrics = map[string]bool{
	// go.opentelemetry.io/contrib/instrumentation/runtime - goroutine and heap gauges
	"process.runtime.go.goroutines":         true,
	"process.runtime.go.mem.heap_alloc":     true,
	"process.runtime.go.mem.heap_idle":      true,
	"process.runtime.go.mem.heap_inuse":     true,
	"process.runtime.go.mem.heap_objects":   true,
	"process.runtime.go.mem.heap_released":  true,
	"process.runtime.go.mem.heap_sys":       true,
	"process.runtime.go.mem.live_objects":   true,
	// OTel semantic conventions go.* runtime metrics
	"go.goroutine.count":   true,
	"go.memory.used":       true,
	"go.memory.limit":      true,
	"go.memory.gc.goal":    true,
	"go.processor.limit":   true,
	"go.config.gogc":       true,
	// Standard process gauge metrics
	"process.cpu.utilization": true,
	"process.uptime":           true,
	"process.memory.usage":     true,
}

// KnownCumulativeMetrics lists well-known cumulative/counter metric names to forward.
// Exported so the collector plugin can reuse the same list.
var KnownCumulativeMetrics = map[string]bool{
	// go.opentelemetry.io/contrib/instrumentation/runtime - cumulative counters
	"process.runtime.go.cgo.calls":       true,
	"process.runtime.go.gc.count":        true,
	"process.runtime.go.gc.pause_total_ns": true,
	// OTel semantic conventions go.* runtime metrics
	"go.memory.allocated":   true,
	"go.memory.allocations": true,
	// Standard process cumulative metrics
	"process.cpu.time": true,
}

// MetricsExporter exports OpenTelemetry metrics to comprehend.dev.
// Implements sdkmetric.Exporter. Use with sdkmetric.NewPeriodicReader.
type MetricsExporter struct {
	connection           *WebSocketConnection
	customCumulativeSpecs []CustomMetricSpecification
	customTimeSeriesSpecs []CustomMetricSpecification
}

func newMetricsExporter(connection *WebSocketConnection) *MetricsExporter {
	return &MetricsExporter{connection: connection}
}

// UpdateCustomMetrics updates the custom metric specifications received from the server.
func (e *MetricsExporter) UpdateCustomMetrics(specs []CustomMetricSpecification) {
	var cumulative, timeseries []CustomMetricSpecification
	for _, s := range specs {
		switch s.Type {
		case "cumulative":
			cumulative = append(cumulative, s)
		case "timeseries":
			timeseries = append(timeseries, s)
		}
	}
	e.customCumulativeSpecs = cumulative
	e.customTimeSeriesSpecs = timeseries
}

// Temporality returns CumulativeTemporality for all instrument kinds.
func (e *MetricsExporter) Temporality(_ sdkmetric.InstrumentKind) metricdata.Temporality {
	return metricdata.CumulativeTemporality
}

// Aggregation returns the default aggregation for each instrument kind.
func (e *MetricsExporter) Aggregation(kind sdkmetric.InstrumentKind) sdkmetric.Aggregation {
	return sdkmetric.AggregationDefault{}
}

// Export processes and sends the given metrics to comprehend.dev.
func (e *MetricsExporter) Export(_ context.Context, rm *metricdata.ResourceMetrics) error {
	serviceSubject := e.getServiceSubject(rm)

	for _, scopeMetrics := range rm.ScopeMetrics {
		for _, metric := range scopeMetrics.Metrics {
			name := metric.Name
			unit := metric.Unit

			// Skip histograms
			switch metric.Data.(type) {
			case metricdata.Histogram[int64], metricdata.Histogram[float64]:
				continue
			}

			// Check well-known gauge metrics
			if KnownGaugeMetrics[name] && serviceSubject != "" {
				e.sendTimeSeriesData(serviceSubject, name, unit, metric.Data, nil)
				continue
			}

			// Check well-known cumulative metrics
			if KnownCumulativeMetrics[name] && serviceSubject != "" {
				e.sendCumulativeData(serviceSubject, name, unit, metric.Data, nil)
				continue
			}

			// Check custom timeseries specs
			for _, spec := range e.customTimeSeriesSpecs {
				if spec.ID == name {
					e.sendTimeSeriesData(spec.Subject, name, unit, metric.Data, spec.Attributes)
					break
				}
			}

			// Check custom cumulative specs
			for _, spec := range e.customCumulativeSpecs {
				if spec.ID == name {
					e.sendCumulativeData(spec.Subject, name, unit, metric.Data, spec.Attributes)
					break
				}
			}
		}
	}

	return nil
}

func (e *MetricsExporter) sendTimeSeriesData(subject, name, unit string, data metricdata.Aggregation, filterAttrs []string) {
	var points []TimeSeriesDataPoint

	switch d := data.(type) {
	case metricdata.Gauge[int64]:
		for _, dp := range d.DataPoints {
			points = append(points, TimeSeriesDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  timeToHrTime(dp.Time),
				Value:      float64(dp.Value),
				Unit:       unit,
				Attributes: attributeSetToMap(dp.Attributes, filterAttrs),
			})
		}
	case metricdata.Gauge[float64]:
		for _, dp := range d.DataPoints {
			points = append(points, TimeSeriesDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  timeToHrTime(dp.Time),
				Value:      dp.Value,
				Unit:       unit,
				Attributes: attributeSetToMap(dp.Attributes, filterAttrs),
			})
		}
	case metricdata.Sum[int64]:
		for _, dp := range d.DataPoints {
			points = append(points, TimeSeriesDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  timeToHrTime(dp.Time),
				Value:      float64(dp.Value),
				Unit:       unit,
				Attributes: attributeSetToMap(dp.Attributes, filterAttrs),
			})
		}
	case metricdata.Sum[float64]:
		for _, dp := range d.DataPoints {
			points = append(points, TimeSeriesDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  timeToHrTime(dp.Time),
				Value:      dp.Value,
				Unit:       unit,
				Attributes: attributeSetToMap(dp.Attributes, filterAttrs),
			})
		}
	}

	if len(points) > 0 {
		e.connection.SendMessage(&TimeSeriesMetricsMessage{
			Event: "timeseries",
			Seq:   e.connection.NextSeq(),
			Data:  points,
		})
	}
}

func (e *MetricsExporter) sendCumulativeData(subject, name, unit string, data metricdata.Aggregation, filterAttrs []string) {
	var points []CumulativeDataPoint

	switch d := data.(type) {
	case metricdata.Sum[int64]:
		for _, dp := range d.DataPoints {
			points = append(points, CumulativeDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  timeToHrTime(dp.Time),
				Value:      float64(dp.Value),
				Unit:       unit,
				Attributes: attributeSetToMap(dp.Attributes, filterAttrs),
			})
		}
	case metricdata.Sum[float64]:
		for _, dp := range d.DataPoints {
			points = append(points, CumulativeDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  timeToHrTime(dp.Time),
				Value:      dp.Value,
				Unit:       unit,
				Attributes: attributeSetToMap(dp.Attributes, filterAttrs),
			})
		}
	case metricdata.Gauge[int64]:
		for _, dp := range d.DataPoints {
			points = append(points, CumulativeDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  timeToHrTime(dp.Time),
				Value:      float64(dp.Value),
				Unit:       unit,
				Attributes: attributeSetToMap(dp.Attributes, filterAttrs),
			})
		}
	case metricdata.Gauge[float64]:
		for _, dp := range d.DataPoints {
			points = append(points, CumulativeDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  timeToHrTime(dp.Time),
				Value:      dp.Value,
				Unit:       unit,
				Attributes: attributeSetToMap(dp.Attributes, filterAttrs),
			})
		}
	}

	if len(points) > 0 {
		e.connection.SendMessage(&CumulativeMetricsMessage{
			Event: "cumulative",
			Seq:   e.connection.NextSeq(),
			Data:  points,
		})
	}
}

func (e *MetricsExporter) getServiceSubject(rm *metricdata.ResourceMetrics) string {
	if rm.Resource == nil {
		return ""
	}
	attrs := rm.Resource.Attributes()
	var name, namespace string
	for _, kv := range attrs {
		switch string(kv.Key) {
		case "service.name":
			name = kv.Value.AsString()
		case "service.namespace":
			namespace = kv.Value.AsString()
		}
	}
	environment := otelattrs.DeploymentEnvironment(attributeGetter(attrs))
	if name == "" {
		return ""
	}
	idString := "service:" + name + ":" + namespace + ":" + environment
	hash := sha256.Sum256([]byte(idString))
	return hex.EncodeToString(hash[:])
}

// ForceFlush is a no-op.
func (e *MetricsExporter) ForceFlush(_ context.Context) error {
	return nil
}

// Shutdown is a no-op (the connection is managed by ComprehendSDK).
func (e *MetricsExporter) Shutdown(_ context.Context) error {
	return nil
}

func timeToHrTime(t interface{ UnixNano() int64 }) HrTime {
	nanos := t.UnixNano()
	return HrTime{nanos / 1e9, nanos % 1e9}
}

func attributeSetToMap(attrs attribute.Set, filterKeys []string) map[string]AttributeType {
	result := make(map[string]AttributeType)
	iter := attrs.Iter()
	for iter.Next() {
		kv := iter.Attribute()
		key := string(kv.Key)
		if filterKeys != nil {
			found := false
			for _, fk := range filterKeys {
				if fk == key {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		result[key] = kv.Value.AsString()
	}
	return result
}
