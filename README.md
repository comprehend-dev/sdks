# comprehend.dev SDKs

This repository contains the sources for elements of the comprehend.dev SDK, to
enable organizations who wish to either audit the dependencies or build them
from source rather than using pre-built versions should security policies
require it.

## Metics SDK for TypeScript/JavaScript

Supports ingestion of metrics from TypeScript and JavaScript, either in the
browser or server side.

## Metrics SDK for React

Builds upon the Metrics SDK for TypeScript/JavaScript by providing some React
hooks that can be used, for example, to ingest a metric when a component is
mounted, which can be useful in counting usage of some features.
