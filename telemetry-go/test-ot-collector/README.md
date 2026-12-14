# Test OpenTelemetry Collector with comprehend.dev

This directory contains a complete example of using the OpenTelemetry Collector with the comprehend.dev exporter.

## Contents

- `test-ot-collector` - Custom OpenTelemetry Collector with comprehend.dev exporter
- `config.yaml` - Collector configuration
- `sample-app/` - Sample Go application that sends traces to the collector

## Quick Start

### 1. Set up your comprehend.dev token

Create a `key` file with your comprehend.dev SDK token:

```bash
# Copy the example file
cp key.example key

# Edit the file and replace YOUR_TOKEN_HERE with your actual token
# Your token should look like: comprehend_XXXXXXXXXXXXX
```

Or set it directly:

```bash
echo "comprehend_YOUR_TOKEN_HERE" > key
```

### 2. Build the collector

```bash
go build -o test-ot-collector .
```

### 3. Build the sample application

```bash
cd sample-app
go build -o sample-app .
cd ..
```

### 4. Start the collector

In one terminal:

```bash
export COMPREHEND_SDK_TOKEN=$(cat key)
./test-ot-collector --config=config.yaml
```

Or use the helper script:

```bash
./run.sh
```

You should see output like:
```
2025-01-11T18:00:00.000Z	info	service@v0.139.0/service.go:135	Starting test-ot-collector...	{"Version": "1.0.0", "NumCPU": 8}
2025-01-11T18:00:00.000Z	info	service@v0.139.0/service.go:148	Everything is ready. Begin running and processing data.
```

### 5. Run the sample application

In another terminal:

```bash
cd sample-app
./sample-app
```

The sample app will:
1. Start an HTTP server on port 8081
2. Generate test traffic (HTTP requests with database operations)
3. Send traces to the collector on localhost:4317

## What You'll See

### In the Collector Output

The collector logs traces it receives and forwards them to comprehend.dev:

```
Trace received with spans:
  - GET /users (with sqlite database query)
  - GET /products (with postgresql database query)
  - POST /orders (with mysql insert and external HTTP call)
```

### In comprehend.dev

The traces will appear in your comprehend.dev dashboard showing:
- **Service**: sample-go-app (namespace: test, environment: development)
- **HTTP Routes**:
  - GET /users
  - GET /products
  - POST /orders
- **Database Operations**:
  - SQLite: `SELECT id, name, email FROM users WHERE active = ?`
  - PostgreSQL: `SELECT * FROM products WHERE category IN (?, ?, ?)`
  - MySQL: `INSERT INTO orders (...) VALUES (?, ?, ?, ?), (?, ?, ?, ?)`
- **External HTTP Calls**:
  - POST https://payment.example.com/api/v1/charge

## Architecture

```
┌──────────────┐      OTLP/gRPC       ┌─────────────────┐
│  Sample App  │─────────────────────▶│                 │
│  (Port 8081) │    localhost:4317    │   Collector     │
└──────────────┘                      │  (Port 4317)    │
                                      │                 │
                                      │  - OTLP Receiver│
                                      │  - Batch Proc   │
                                      │  - Debug Export │
                                      │  - comprehend   │
                                      │    Exporter     │
                                      └────────┬────────┘
                                               │ WebSocket
                                               ▼
                                      ┌─────────────────┐
                                      │ comprehend.dev  │
                                      │  (your-org)     │
                                      └─────────────────┘
```

## Configuration Details

### Collector (config.yaml)

- **Receivers**: OTLP (gRPC on 4317, HTTP on 4318)
- **Processors**: Batch (1s timeout, 1024 batch size)
- **Exporters**:
  - comprehend.dev (organization: your-org - configured in config.yaml)
  - debug (logs to console)

### Sample App

- **Service Name**: sample-go-app
- **Namespace**: test
- **Environment**: development
- **Exporter**: OTLP/gRPC to localhost:4317

## Modifying the Example

### Add More Traces

Edit `sample-app/main.go` to add more routes or operations:

```go
http.Handle("/new-route", otelhttp.NewHandler(http.HandlerFunc(handleNewRoute), "GET /new-route"))
```

### Change Collector Config

Edit `config.yaml` to:
- Add more processors (e.g., resource, attributes)
- Add more exporters (e.g., file, otlp)
- Change batch settings

### Rebuild

```bash
# Rebuild collector
go build -o test-ot-collector .

# Rebuild sample app
cd sample-app
go build -o sample-app .
```

## Troubleshooting

### Collector won't start

- Check that ports 4317 and 4318 are not in use
- Verify COMPREHEND_SDK_TOKEN is set: `echo $COMPREHEND_SDK_TOKEN`
- Check config.yaml for syntax errors

### Sample app can't connect

- Ensure collector is running first
- Check collector is listening: `netstat -an | grep 4317`
- Try running with more verbose logging

### No traces in comprehend.dev

- Check collector logs for errors
- Verify organization name is correct in config.yaml
- Verify token is valid
- Check network connectivity to ingestion.comprehend.dev

## Files

```
test-ot-collector/
├── README.md              # This file
├── main.go                # Collector source
├── go.mod                 # Collector dependencies
├── config.yaml            # Collector configuration
├── key                    # comprehend.dev token
├── test-ot-collector      # Collector binary (compiled)
└── sample-app/
    ├── main.go            # Sample app source
    ├── go.mod             # Sample app dependencies
    └── sample-app         # Sample app binary (compiled)
```

## Next Steps

1. **Explore comprehend.dev dashboard** - View the service map, traces, and metrics
2. **Add more services** - Create additional sample apps that communicate with each other
3. **Customize queries** - Modify SQL statements to see query normalization in action
4. **Try error scenarios** - Add error handling to see error tracking
5. **Performance testing** - Generate more traffic to test throughput

## Learn More

- [comprehend.dev Documentation](https://comprehend.dev/)
- [OpenTelemetry Collector](https://opentelemetry.io/docs/collector/)
- [OTLP Specification](https://opentelemetry.io/docs/specs/otlp/)
