package telemetry

import "runtime/debug"

// HrTime represents high-resolution time as [seconds, nanoseconds]
type HrTime [2]int64

// AttributeType is a value that can be sent as an attribute (string, number, or bool)
type AttributeType interface{}

// Message types

// Every ack other than ack-authorized may carry a "warning": what of the message ingestion
// rejected and why. A rejected message is not sent again; nothing could make it pass.

// InitMessage is sent to initialize the connection with authentication
type InitMessage struct {
	Event           string `json:"event"`
	ProtocolVersion int    `json:"protocolVersion"`
	Token           string `json:"token"`
	// Logged by ingestion, so it can tell which SDK versions are still in use.
	SDK *SDKInfo `json:"sdk,omitempty"`
}

// SDKInfo names the SDK in the init message.
type SDKInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

const sdkModulePath = "github.com/comprehend-dev/sdks/telemetry-go"

// sdkVersion is the version of this module the application was built with.
func sdkVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	if info.Main.Path == sdkModulePath {
		return info.Main.Version
	}
	for _, dep := range info.Deps {
		if dep.Path == sdkModulePath {
			if dep.Replace != nil {
				return dep.Replace.Version
			}
			return dep.Version
		}
	}
	return "unknown"
}

// NewInitMessage creates an initialization message
func NewInitMessage(token string) *InitMessage {
	return &InitMessage{
		Event:           "init",
		ProtocolVersion: 2,
		Token:           token,
		SDK:             &SDKInfo{Name: sdkModulePath, Version: sdkVersion()},
	}
}

// Context messages

// StartProcessContextMessage is sent to associate resource attributes with a service
type StartProcessContextMessage struct {
	Event             string                     `json:"event"`
	Seq               int                        `json:"seq"`
	Timestamp         HrTime                     `json:"timestamp"`
	IngestionID       string                     `json:"ingestionId"`
	Type              string                     `json:"type"`
	ServiceEntityHash string                     `json:"serviceEntityHash"`
	Resources         map[string]AttributeType   `json:"resources"`
}

// Entity messages

// NewObservedServiceMessage represents a discovered service
type NewObservedServiceMessage struct {
	Event       string  `json:"event"`
	Type        string  `json:"type"`
	Hash        string  `json:"hash"`
	Name        string  `json:"name"`
	Namespace   *string `json:"namespace,omitempty"`
	Environment *string `json:"environment,omitempty"`
}

// NewObservedHttpRouteMessage represents a discovered HTTP route
type NewObservedHttpRouteMessage struct {
	Event  string `json:"event"`
	Type   string `json:"type"`
	Hash   string `json:"hash"`
	Parent string `json:"parent"`
	Method string `json:"method"`
	Route  string `json:"route"`
}

// NewObservedDatabaseMessage represents a discovered database
type NewObservedDatabaseMessage struct {
	Event  string  `json:"event"`
	Type   string  `json:"type"`
	Hash   string  `json:"hash"`
	System string  `json:"system"`
	Name   *string `json:"name,omitempty"`
	Host   *string `json:"host,omitempty"`
	Port   *int    `json:"port,omitempty"`
}

// NewObservedHttpServiceMessage represents a discovered HTTP service
type NewObservedHttpServiceMessage struct {
	Event    string `json:"event"`
	Type     string `json:"type"`
	Hash     string `json:"hash"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
}

// Interaction messages

// NewObservedHttpRequestMessage represents a discovered HTTP request interaction
type NewObservedHttpRequestMessage struct {
	Event string `json:"event"`
	Type  string `json:"type"`
	Hash  string `json:"hash"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// NewObservedDatabaseConnectionMessage represents a discovered database connection
type NewObservedDatabaseConnectionMessage struct {
	Event string  `json:"event"`
	Type  string  `json:"type"`
	Hash  string  `json:"hash"`
	From  string  `json:"from"`
	To    string  `json:"to"`
	User  *string `json:"user,omitempty"`
}

// Observation messages

// ObservationMessage contains a batch of observations
type ObservationMessage struct {
	Event        string        `json:"event"`
	Seq          int           `json:"seq"`
	Observations []interface{} `json:"observations"`
}

// HttpClientObservation represents an HTTP client request observation
type HttpClientObservation struct {
	Type          string  `json:"type"`
	Subject       string  `json:"subject"`
	SpanID        string  `json:"spanId"`
	TraceID       string  `json:"traceId"`
	Timestamp     HrTime  `json:"timestamp"`
	Path          string  `json:"path"`
	Method        string  `json:"method"`
	Duration      HrTime  `json:"duration"`
	Status        *int    `json:"status,omitempty"`
	HttpVersion   *string `json:"httpVersion,omitempty"`
	RequestBytes  *int64  `json:"requestBytes,omitempty"`
	ResponseBytes *int64  `json:"responseBytes,omitempty"`
	ErrorMessage  *string `json:"errorMessage,omitempty"`
	ErrorType     *string `json:"errorType,omitempty"`
	Stack         *string `json:"stack,omitempty"`
}

// HttpServerObservation represents an HTTP server request observation
type HttpServerObservation struct {
	Type          string  `json:"type"`
	Subject       string  `json:"subject"`
	SpanID        string  `json:"spanId"`
	TraceID       string  `json:"traceId"`
	Timestamp     HrTime  `json:"timestamp"`
	Path          string  `json:"path"`
	Status        int     `json:"status"`
	Duration      HrTime  `json:"duration"`
	HttpVersion   *string `json:"httpVersion,omitempty"`
	RequestBytes  *int64  `json:"requestBytes,omitempty"`
	ResponseBytes *int64  `json:"responseBytes,omitempty"`
	UserAgent     *string `json:"userAgent,omitempty"`
	ErrorMessage  *string `json:"errorMessage,omitempty"`
	ErrorType     *string `json:"errorType,omitempty"`
	Stack         *string `json:"stack,omitempty"`
}

// CustomObservation represents a custom span observation
type CustomObservation struct {
	Type         string                   `json:"type"`
	Subject      string                   `json:"subject"`
	ID           string                   `json:"id"`
	SpanID       string                   `json:"spanId"`
	TraceID      string                   `json:"traceId"`
	Timestamp    HrTime                   `json:"timestamp"`
	Duration     HrTime                   `json:"duration"`
	Attributes   map[string]AttributeType `json:"attributes"`
	ErrorMessage *string                  `json:"errorMessage,omitempty"`
	ErrorType    *string                  `json:"errorType,omitempty"`
	Stack        *string                  `json:"stack,omitempty"`
}

// DatabaseQueryMessage is sent for each SQL database query
type DatabaseQueryMessage struct {
	Event        string  `json:"event"`
	Seq          int     `json:"seq"`
	Query        string  `json:"query"`
	From         string  `json:"from"`
	To           string  `json:"to"`
	Timestamp    HrTime  `json:"timestamp"`
	Duration     HrTime  `json:"duration"`
	TraceID      *string `json:"traceId,omitempty"`
	SpanID       *string `json:"spanId,omitempty"`
	ReturnedRows *int64  `json:"returnedRows,omitempty"`
	ErrorMessage *string `json:"errorMessage,omitempty"`
	ErrorType    *string `json:"errorType,omitempty"`
	Stack        *string `json:"stack,omitempty"`
}

// TraceSpansMessage reports span identity and parent relationships
type TraceSpansMessage struct {
	Event string      `json:"event"`
	Seq   int         `json:"seq"`
	Data  []TraceSpan `json:"data"`
}

// TraceSpan represents a single span's trace relationship
type TraceSpan struct {
	Trace     string `json:"trace"`
	Span      string `json:"span"`
	Parent    string `json:"parent"`
	Name      string `json:"name"`
	Timestamp HrTime `json:"timestamp"`
}

// Metrics messages

// TimeSeriesMetricsMessage contains gauge/timeseries metric data points
type TimeSeriesMetricsMessage struct {
	Event string                `json:"event"`
	Seq   int                   `json:"seq"`
	Data  []TimeSeriesDataPoint `json:"data"`
}

// TimeSeriesDataPoint is a single gauge metric data point
type TimeSeriesDataPoint struct {
	Subject    string                   `json:"subject"`
	Type       string                   `json:"type"`
	Timestamp  HrTime                   `json:"timestamp"`
	Value      float64                  `json:"value"`
	Unit       string                   `json:"unit"`
	Attributes map[string]AttributeType `json:"attributes"`
}

// CumulativeMetricsMessage contains cumulative/counter metric data points
type CumulativeMetricsMessage struct {
	Event string               `json:"event"`
	Seq   int                  `json:"seq"`
	Data  []CumulativeDataPoint `json:"data"`
}

// CumulativeDataPoint is a single cumulative metric data point
type CumulativeDataPoint struct {
	Subject    string                   `json:"subject"`
	Type       string                   `json:"type"`
	Timestamp  HrTime                   `json:"timestamp"`
	Value      float64                  `json:"value"`
	Unit       string                   `json:"unit"`
	Attributes map[string]AttributeType `json:"attributes"`
}

// Acknowledgment messages

// InitAck acknowledges successful authorization
type InitAck struct {
	Type          string                    `json:"type"`
	CustomMetrics []CustomMetricSpecification `json:"customMetrics"`
}

// ObservedAck acknowledges receipt of an entity or interaction
type ObservedAck struct {
	Type string `json:"type"`
	Hash string `json:"hash"`
}

// ObservationsAck acknowledges receipt of observations
type ObservationsAck struct {
	Type string `json:"type"`
	Seq  int    `json:"seq"`
}

// ContextAck acknowledges receipt of context
type ContextAck struct {
	Type string `json:"type"`
	Seq  int    `json:"seq"`
}

// TraceSpansAck acknowledges receipt of trace spans
type TraceSpansAck struct {
	Type string `json:"type"`
	Seq  int    `json:"seq"`
}

// DatabaseQueryAck acknowledges receipt of a database query
type DatabaseQueryAck struct {
	Type string `json:"type"`
	Seq  int    `json:"seq"`
}

// TimeSeriesMetricsAck acknowledges receipt of timeseries metrics
type TimeSeriesMetricsAck struct {
	Type string `json:"type"`
	Seq  int    `json:"seq"`
}

// CumulativeMetricsAck acknowledges receipt of cumulative metrics
type CumulativeMetricsAck struct {
	Type string `json:"type"`
	Seq  int    `json:"seq"`
}

// CustomMetricChange updates the custom metric specifications
type CustomMetricChange struct {
	Type          string                    `json:"type"`
	CustomMetrics []CustomMetricSpecification `json:"customMetrics"`
}

// CustomMetricSpecification describes a server-configured custom metric or span observation.
// Type is "cumulative", "timeseries", or "span".
// For cumulative/timeseries: ID, Subject, and Attributes are used.
// For span: Subject and Rule are used.
type CustomMetricSpecification struct {
	Type       string           `json:"type"`
	ID         string           `json:"id,omitempty"`
	Subject    string           `json:"subject"`
	Attributes []string         `json:"attributes,omitempty"`
	Rule       *SpanMatcherRule `json:"rule,omitempty"`
}

// SpanMatcherRule is a rule for matching spans (used in custom span observations)
type SpanMatcherRule struct {
	Kind  string           `json:"kind"`
	Value string           `json:"value,omitempty"`
	Key   string           `json:"key,omitempty"`
	Rules []SpanMatcherRule `json:"rules,omitempty"`
}
