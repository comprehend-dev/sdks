package collector

import (
	"errors"

	"go.opentelemetry.io/collector/config/configopaque"
)

// Config defines configuration for the comprehend.dev exporter
type Config struct {
	// Organization is the comprehend.dev organization name
	Organization string `mapstructure:"organization"`

	// Token is the authentication token for comprehend.dev
	Token configopaque.String `mapstructure:"token"`

	// Endpoint is the WebSocket endpoint (optional, defaults to wss://ingestion.comprehend.dev)
	Endpoint string `mapstructure:"endpoint"`
}

// Validate checks if the exporter configuration is valid
func (cfg *Config) Validate() error {
	if cfg.Organization == "" {
		return errors.New("organization is required")
	}
	if cfg.Token == "" {
		return errors.New("token is required")
	}
	return nil
}
