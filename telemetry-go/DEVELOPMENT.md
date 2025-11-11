# Development Guide

This guide covers development setup, testing, and release procedures for the telemetry-go SDK.

## Prerequisites

- Go 1.23 or later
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
├── processor.go              # Main span processor implementation
├── processor_test.go         # Processor tests
├── sql_analyzer.go           # SQL query analysis
├── sql_analyzer_test.go      # SQL analyzer tests (44 test cases)
├── websocket.go             # WebSocket connection management
├── websocket_test.go        # WebSocket tests
├── wire_protocol.go         # Message type definitions
├── README.md                # User documentation
└── DEVELOPMENT.md           # This file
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
go test -v -run TestSQLAnalyzer ./...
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

- **SQL Analyzer Tests**: 44 comprehensive test cases covering:
  - Basic CRUD operations
  - Complex queries (JOINs, CTEs, subqueries)
  - Quoted identifiers (all styles)
  - VALUES and IN clause collapsing
  - Edge cases and bulk operations

- **Processor Tests**: Tests for:
  - Processor creation and configuration
  - Service discovery
  - Connection string parsing
  - Hash generation
  - Table operation extraction

- **WebSocket Tests**: Basic tests for:
  - Connection management
  - Message queuing
  - Graceful shutdown

### Integration Testing

For integration testing with a real application:

1. Set up a test service with OpenTelemetry instrumentation
2. Point it to your development ingestion endpoint
3. Generate traffic and verify observations are sent correctly

## Debugging

Enable debug logging:
```go
processor := telemetry.NewProcessor(
	"your-org",
	token,
	telemetry.WithDebug(),
)
```

Or use a custom logger:
```go
import "log/slog"

logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
	Level: slog.LevelDebug,
}))

processor := telemetry.NewProcessor(
	"your-org",
	token,
	telemetry.WithLogger(logger),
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

Since this module is in a subdirectory of a monorepo, use subdirectory-prefixed tags:

1. **Version Bump**: Update version references in documentation

2. **Changelog**: Update CHANGELOG.md with release notes

3. **Tag Release** (with subdirectory prefix):
```bash
git tag telemetry-go/v1.0.0
git push origin telemetry-go/v1.0.0
```

4. **Verify**: Test the module can be imported:
```bash
go get github.com/comprehend-dev/sdks/telemetry-go@telemetry-go/v1.0.0
```

## Module Publishing

The Go module is published by pushing tags to the GitHub repository. Go's module proxy (proxy.golang.org) will automatically discover and cache it when users request it.

### Key Points for Monorepo Setup

- **Module path**: `github.com/comprehend-dev/sdks/telemetry-go`
- **Tag format**: `telemetry-go/v1.0.0` (subdirectory prefix required)
- **Documentation**: Automatically appears at `https://pkg.go.dev/github.com/comprehend-dev/sdks/telemetry-go`

The subdirectory prefix in the tag tells Go which module in the monorepo the version applies to.

## Troubleshooting

### Tests Failing

- Ensure you're using Go 1.23+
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
