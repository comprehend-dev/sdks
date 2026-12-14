# Development Guide

This guide covers development setup, testing, and release procedures for the telemetry-go SDK.

## Prerequisites

- Go 1.24 or later
- Git

## Setup

1. Clone the repository:
```bash
git clone <repository-url>
cd sdks/telemetry-go
```

2. Install dependencies:
```bash
go mod download
```

3. Verify the setup:
```bash
go build ./...
go test ./...
```

## Project Structure

```
telemetry-go/
├── go.mod                    # Go module definition
├── go.sum                    # Dependency checksums
├── sdk.go                    # ComprehendSDK entry point and options
├── processor.go              # Span processor implementation
├── span_analyzer.go          # Extraction of HTTP and database details from spans
├── metrics_exporter.go       # Metrics exporter
├── websocket.go              # WebSocket connection management
├── pending.go                # Unacknowledged messages, resent after a reconnect
├── wire_protocol.go          # Message type definitions
├── *_test.go                 # Tests
├── collector/                # OpenTelemetry Collector exporter
├── examples/                 # Example application using the SDK
├── test-ot-collector/        # Example custom collector with a sample app
├── README.md                 # User documentation
├── DEVELOPMENT.md            # This file
└── RELEASING.md              # Release instructions
```

## Running Tests

Run all tests:
```bash
go test ./...
```

Run tests with verbose output:
```bash
go test -v ./...
```

Run specific tests:
```bash
go test -v -run TestMetricsExporter ./...
```

Run tests with coverage:
```bash
go test -cover ./...
```

Generate coverage report:
```bash
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

## Code Quality

### Formatting

Format code using gofmt:
```bash
go fmt ./...
```

### Linting

Use golangci-lint for comprehensive linting:
```bash
golangci-lint run
```

### Vet

Run go vet to find suspicious code:
```bash
go vet ./...
```

## Testing Strategy

### Unit Tests

- **Processor and span analyzer tests**: service discovery, HTTP and database
  extraction, connection string parsing, hash generation
- **Metrics exporter tests**: which runtime and process metrics are forwarded
- **WebSocket tests**: connection management, message queuing, reconnection
  and graceful shutdown

### Integration Testing

For integration testing with a real application:

1. Set up a test service with OpenTelemetry instrumentation
2. Point it to your development ingestion endpoint
3. Generate traffic and verify observations are sent correctly

## Debugging

Enable debug logging:
```go
comprehend := telemetry.NewComprehendSDK(
	"your-org",
	token,
	telemetry.WithSDKDebug(),
)
```

Or use a custom logger:
```go
import "log/slog"

logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
	Level: slog.LevelDebug,
}))

comprehend := telemetry.NewComprehendSDK(
	"your-org",
	token,
	telemetry.WithSDKLogger(logger),
)
```

## Common Development Tasks

### Adding a New Feature

1. Write tests first (TDD approach)
2. Implement the feature
3. Run tests to verify
4. Update documentation

### Fixing a Bug

1. Write a failing test that reproduces the bug
2. Fix the bug
3. Verify the test passes
4. Add regression test if needed

### Updating Dependencies

Update all dependencies:
```bash
go get -u ./...
go mod tidy
```

Update specific dependency:
```bash
go get -u github.com/gorilla/websocket@latest
go mod tidy
```

## Release Process

See [RELEASING.md](RELEASING.md) for the step-by-step release instructions.

There is no version number in the source: a release is a git tag, and the SDK
reports the version it was built at to ingestion, reading it from the Go build
info. Since this module is in a subdirectory of a monorepo, tags carry a
subdirectory prefix, such as `telemetry-go/v1.0.1`.

## Module Publishing

The Go module is published by pushing tags to the GitHub repository. Go's module proxy (proxy.golang.org) will automatically discover and cache it when users request it.

### Key Points for Monorepo Setup

- **Module path**: `github.com/comprehend-dev/sdks/telemetry-go`
- **Tag format**: `telemetry-go/v1.0.0` (subdirectory prefix required)
- **Documentation**: Automatically appears at `https://pkg.go.dev/github.com/comprehend-dev/sdks/telemetry-go`

The subdirectory prefix in the tag tells Go which module in the monorepo the version applies to.

## Troubleshooting

### Tests Failing

- Ensure you're using Go 1.24+
- Run `go mod download` to ensure all dependencies are present
- Check for conflicts with other installed modules

### Build Errors

- Run `go mod tidy` to clean up dependencies
- Verify your GOPATH is set correctly
- Clear module cache: `go clean -modcache`

### WebSocket Connection Issues

- Check network connectivity to ingestion.comprehend.dev
- Verify your organization name and token are correct
- Enable debug logging to see connection attempts

## Contributing

When contributing:

1. Fork the repository
2. Create a feature branch
3. Write tests for your changes
4. Ensure all tests pass
5. Submit a pull request

## Support

For questions or issues:
- File an issue on GitHub
- Contact support at support@comprehend.dev
