#!/bin/bash
set -e

# Load token
export COMPREHEND_SDK_TOKEN=$(cat key)

echo "========================================="
echo "Test OpenTelemetry Collector Setup"
echo "========================================="
echo ""
echo "Organization: your-org (configured in config.yaml)"
echo "Token: ${COMPREHEND_SDK_TOKEN:0:20}..."
echo ""

# Check if collector binary exists
if [ ! -f "./test-ot-collector" ]; then
    echo "ERROR: Collector binary not found. Please build it first:"
    echo "  go build -o test-ot-collector ."
    exit 1
fi

# Check if sample app binary exists
if [ ! -f "./sample-app/sample-app" ]; then
    echo "ERROR: Sample app binary not found. Please build it first:"
    echo "  cd sample-app && go build -o sample-app ."
    exit 1
fi

echo "Starting OpenTelemetry Collector..."
echo "(Press Ctrl+C to stop)"
echo ""

# Start collector
./test-ot-collector --config=config.yaml
