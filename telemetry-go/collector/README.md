# comprehend.dev OpenTelemetry Collector Exporter

The comprehend.dev Collector Exporter allows you to send traces and metrics from the OpenTelemetry Collector to comprehend.dev for centralized telemetry processing across multiple services.

## Documentation

**See the main [README.md](../README.md#collector-exporter) for complete documentation**, including:

- When to use the Collector vs SDK SpanProcessor
- Building a custom collector
- Configuration examples
- Multi-language client setup (Go, Node.js, Python)
- Architecture diagrams
- What data is captured

## Quick Reference

### Configuration Example

```yaml
exporters:
  comprehenddev:
    organization: "your-org"
    token: "${env:COMPREHEND_SDK_TOKEN}"

service:
  pipelines:
    traces:
      receivers: [otlp]
      processors: [batch]
      exporters: [comprehenddev]
```

See [example-config.yaml](./example-config.yaml) for a complete configuration file with comments.

### Building a Custom Collector

```go
import comprehendexporter "github.com/comprehend-dev/sdks/telemetry-go/collector"

// In your components() function:
comprehendType, err := component.NewType(comprehendexporter.TypeStr)
if err != nil {
    return factories, err
}
factories.Exporters[comprehendType] = comprehendexporter.NewFactory()
```

See the [main README](../README.md#option-2-create-new-collector-from-scratch) for step-by-step instructions.

## Files in this Directory

- `config.go` - Configuration struct and validation
- `factory.go` - Collector exporter factory
- `exporter.go` - Main exporter implementation
- `pdata_helpers.go` - Helper functions for pdata span processing
- `example-config.yaml` - Complete example configuration with comments
