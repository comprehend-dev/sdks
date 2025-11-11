package main

import (
	"log"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/confmap/provider/envprovider"
	"go.opentelemetry.io/collector/confmap/provider/fileprovider"
	"go.opentelemetry.io/collector/connector"
	"go.opentelemetry.io/collector/exporter"
	"go.opentelemetry.io/collector/exporter/debugexporter"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/otelcol"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/batchprocessor"
	"go.opentelemetry.io/collector/receiver"
	"go.opentelemetry.io/collector/receiver/otlpreceiver"

	comprehendexporter "github.com/comprehend-dev/sdks/telemetry-go/collector"
)

func main() {
	factories, err := components()
	if err != nil {
		log.Fatalf("failed to build components: %v", err)
	}

	info := component.BuildInfo{
		Command:     "test-ot-collector",
		Description: "Test OpenTelemetry Collector with comprehend.dev exporter",
		Version:     "1.0.0",
	}

	settings := otelcol.CollectorSettings{
		BuildInfo: info,
		Factories: func() (otelcol.Factories, error) {
			return factories, nil
		},
		ConfigProviderSettings: otelcol.ConfigProviderSettings{
			ResolverSettings: confmap.ResolverSettings{
				URIs:          []string{"file:config.yaml"},
				DefaultScheme: "file",
				ProviderFactories: []confmap.ProviderFactory{
					fileprovider.NewFactory(),
					envprovider.NewFactory(),
				},
			},
		},
	}

	if err := run(settings); err != nil {
		log.Fatal(err)
	}
}

func components() (otelcol.Factories, error) {
	var err error
	factories := otelcol.Factories{}

	// Create type for OTLP receiver
	otlpType, err := component.NewType("otlp")
	if err != nil {
		return factories, err
	}

	// Create type for batch processor
	batchType, err := component.NewType("batch")
	if err != nil {
		return factories, err
	}

	// Create type for debug/logging exporter
	debugType, err := component.NewType("debug")
	if err != nil {
		return factories, err
	}

	// Create type for comprehend.dev exporter
	comprehendType, err := component.NewType(comprehendexporter.TypeStr)
	if err != nil {
		return factories, err
	}

	// Initialize maps
	factories.Receivers = map[component.Type]receiver.Factory{
		otlpType: otlpreceiver.NewFactory(),
	}

	factories.Processors = map[component.Type]processor.Factory{
		batchType: batchprocessor.NewFactory(),
	}

	factories.Exporters = map[component.Type]exporter.Factory{
		debugType:      debugexporter.NewFactory(),
		comprehendType: comprehendexporter.NewFactory(),
	}

	factories.Extensions = make(map[component.Type]extension.Factory)
	factories.Connectors = make(map[component.Type]connector.Factory)

	return factories, nil
}

func run(params otelcol.CollectorSettings) error {
	cmd := otelcol.NewCommand(params)
	return cmd.Execute()
}
