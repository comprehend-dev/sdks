"""Comprehend Telemetry - OpenTelemetry integration for comprehend.dev"""

from .sdk import ComprehendSDK
from .span_processor import ComprehendDevSpanProcessor
from .metrics_exporter import ComprehendMetricsExporter
from .websocket_connection import _sdk_version

# Read from the installed package's metadata, so it follows pyproject.toml.
__version__ = _sdk_version()

__all__ = ["ComprehendSDK", "ComprehendDevSpanProcessor", "ComprehendMetricsExporter"]
