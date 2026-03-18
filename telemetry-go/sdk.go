package telemetry

import (
	"context"
	"log/slog"
)

// SDKOption is a functional option for configuring the ComprehendSDK
type SDKOption func(*sdkConfig)

type sdkConfig struct {
	logger *slog.Logger
}

// WithSDKDebug enables debug logging using the default slog logger
func WithSDKDebug() SDKOption {
	return func(c *sdkConfig) {
		if c.logger == nil {
			c.logger = slog.Default()
		}
	}
}

// WithSDKLogger sets a custom slog.Logger for debug output
func WithSDKLogger(logger *slog.Logger) SDKOption {
	return func(c *sdkConfig) {
		c.logger = logger
	}
}

// ComprehendSDK is the main entry point for the comprehend.dev Go telemetry SDK.
// Create one instance per process, then use SpanProcessor() and MetricsExporter()
// to obtain the components to register with the OpenTelemetry SDK.
type ComprehendSDK struct {
	connection     *WebSocketConnection
	spanProcessor  *Processor
	metricsExporter *MetricsExporter
	customMetricListeners []func([]CustomMetricSpecification)
}

// NewComprehendSDK creates a new ComprehendSDK instance and starts the WebSocket connection.
func NewComprehendSDK(organization, token string, opts ...SDKOption) *ComprehendSDK {
	cfg := &sdkConfig{}
	for _, opt := range opts {
		opt(cfg)
	}

	sdk := &ComprehendSDK{}

	sdk.connection = NewWebSocketConnection(organization, token, WebSocketConnectionOptions{
		Logger: cfg.logger,
		OnAuthorized: func(ack *InitAck) {
			sdk.distributeCustomMetrics(ack.CustomMetrics)
		},
		OnCustomMetricChange: func(specs []CustomMetricSpecification) {
			sdk.distributeCustomMetrics(specs)
		},
	})

	return sdk
}

func (sdk *ComprehendSDK) distributeCustomMetrics(specs []CustomMetricSpecification) {
	for _, listener := range sdk.customMetricListeners {
		listener(specs)
	}
}

// SpanProcessor returns the OpenTelemetry SpanProcessor for this SDK.
// The same instance is returned on every call.
func (sdk *ComprehendSDK) SpanProcessor() *Processor {
	if sdk.spanProcessor == nil {
		sdk.spanProcessor = newProcessor(sdk.connection)
		sdk.customMetricListeners = append(sdk.customMetricListeners, func(specs []CustomMetricSpecification) {
			sdk.spanProcessor.UpdateCustomMetrics(specs)
		})
	}
	return sdk.spanProcessor
}

// MetricsExporter returns the OpenTelemetry metric Exporter for this SDK.
// Use it with sdkmetric.NewPeriodicReader. The same instance is returned on every call.
func (sdk *ComprehendSDK) MetricsExporter() *MetricsExporter {
	if sdk.metricsExporter == nil {
		sdk.metricsExporter = newMetricsExporter(sdk.connection)
		sdk.customMetricListeners = append(sdk.customMetricListeners, func(specs []CustomMetricSpecification) {
			sdk.metricsExporter.UpdateCustomMetrics(specs)
		})
	}
	return sdk.metricsExporter
}

// Shutdown gracefully shuts down the SDK and closes the WebSocket connection.
func (sdk *ComprehendSDK) Shutdown(ctx context.Context) error {
	return sdk.connection.Close()
}
