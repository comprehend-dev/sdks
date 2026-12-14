package telemetry

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/comprehend-dev/sdks/telemetry-go/internal/otelattrs"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// ServiceInfo contains information about a service extracted from a span
type ServiceInfo struct {
	Name        string
	Namespace   string
	Environment string
	Hash        string
}

// HTTPRouteInfo contains information about an HTTP route
type HTTPRouteInfo struct {
	Method string
	Route  string
	Hash   string
}

// HTTPClientInfo contains information about an HTTP client request
type HTTPClientInfo struct {
	Protocol string
	Host     string
	Port     int
	Hash     string
}

// DatabaseInfo contains information about a database operation
type DatabaseInfo struct {
	System    string
	Host      string
	Port      int
	Name      string
	User      string
	Statement string
	Hash      string
}

// ErrorInfo contains error information extracted from a span
type ErrorInfo struct {
	Message string
	Type    string
	Stack   string
}

// ExtractServiceInfo extracts service information from a span's resource attributes
func ExtractServiceInfo(s sdktrace.ReadOnlySpan) *ServiceInfo {
	resource := s.Resource()
	attrs := resource.Attributes()

	name := getStringAttributeFromSet(attrs, "service.name")
	if name == "" {
		return nil
	}

	namespace := getStringAttributeFromSet(attrs, "service.namespace")
	environment := otelattrs.DeploymentEnvironment(attributeGetter(attrs))

	idString := "service:" + name + ":" + namespace + ":" + environment
	hash := hashIDString(idString)

	return &ServiceInfo{
		Name:        name,
		Namespace:   namespace,
		Environment: environment,
		Hash:        hash,
	}
}

// ExtractHTTPRouteInfo extracts HTTP route information from a server span
func ExtractHTTPRouteInfo(s sdktrace.ReadOnlySpan, serviceHash string) *HTTPRouteInfo {
	attrs := s.Attributes()

	route := getStringAttribute(attrs, "http.route")
	method := otelattrs.HTTPRequestMethod.String(attributeGetter(attrs))

	if route == "" || method == "" {
		return nil
	}

	idString := "http-route:" + serviceHash + ":" + method + ":" + route
	hash := hashIDString(idString)

	return &HTTPRouteInfo{
		Method: method,
		Route:  route,
		Hash:   hash,
	}
}

// ExtractHTTPPath extracts the HTTP path from a span's attributes
func ExtractHTTPPath(attrs []attribute.KeyValue) string {
	// Try http.target first
	if target := otelattrs.URLPath.String(attributeGetter(attrs)); target != "" {
		if parsed, err := url.Parse(target); err == nil {
			return parsed.Path
		}
		return target
	}

	// Try http.url
	if urlStr := otelattrs.URLFull.String(attributeGetter(attrs)); urlStr != "" {
		if parsed, err := url.Parse(urlStr); err == nil {
			return parsed.Path
		}
	}

	return "/"
}

// ExtractHTTPClientInfo extracts HTTP client information from a client span
func ExtractHTTPClientInfo(s sdktrace.ReadOnlySpan) *HTTPClientInfo {
	attrs := s.Attributes()
	urlStr := otelattrs.URLFull.String(attributeGetter(attrs))
	if urlStr == "" {
		return nil
	}

	parsed, err := url.Parse(urlStr)
	if err != nil {
		return nil
	}

	protocol := strings.TrimSuffix(parsed.Scheme, ":")
	host := parsed.Hostname()
	port := parsed.Port()
	if port == "" {
		if protocol == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	portNum, _ := strconv.Atoi(port)

	idString := "http-service:" + protocol + ":" + host + ":" + strconv.Itoa(portNum)
	hash := hashIDString(idString)

	return &HTTPClientInfo{
		Protocol: protocol,
		Host:     host,
		Port:     portNum,
		Hash:     hash,
	}
}

// ExtractDatabaseInfo extracts database information from a span
func ExtractDatabaseInfo(s sdktrace.ReadOnlySpan) *DatabaseInfo {
	attrs := s.Attributes()
	system := otelattrs.System(attributeGetter(attrs))
	if system == "" {
		return nil
	}

	// Parse connection string
	rawConnection := getStringAttribute(attrs, "db.connection_string")
	var parsed *databaseConnectionInfo
	if rawConnection != "" {
		parsed = parseDatabaseConnectionString(rawConnection)
	} else {
		parsed = &databaseConnectionInfo{
			user: "",
			host: getStringAttribute(attrs, "server.address"),
			port: "",
			name: getStringAttribute(attrs, "db.namespace"),
		}
		if parsed.host == "" {
			parsed.host = getStringAttribute(attrs, "net.peer.name")
		}
		if parsed.host == "" {
			parsed.host = getStringAttribute(attrs, "net.peer.ip")
		}
		if serverPort := getInt64Attribute(attrs, "server.port"); serverPort > 0 {
			parsed.port = strconv.FormatInt(serverPort, 10)
		} else if peerPort := getInt64Attribute(attrs, "net.peer.port"); peerPort > 0 {
			parsed.port = strconv.FormatInt(peerPort, 10)
		}
		if parsed.name == "" {
			parsed.name = getStringAttribute(attrs, "db.name")
		}
	}

	portNum := 0
	if parsed.port != "" {
		portNum, _ = strconv.Atoi(parsed.port)
	}

	idString := "database:" + system + ":" + parsed.host + ":" + parsed.port + ":" + parsed.name
	hash := hashIDString(idString)

	statement := otelattrs.Statement(attributeGetter(attrs))

	return &DatabaseInfo{
		System:    system,
		Host:      parsed.host,
		Port:      portNum,
		Name:      parsed.name,
		User:      parsed.user,
		Statement: statement,
		Hash:      hash,
	}
}

// ExtractErrorInfo extracts error information from a span
func ExtractErrorInfo(s sdktrace.ReadOnlySpan) ErrorInfo {
	var message, errorType, stack string

	// Try to extract from exception event first
	for _, event := range s.Events() {
		if event.Name == "exception" {
			for _, attr := range event.Attributes {
				if attr.Key == "exception.message" {
					message = attr.Value.AsString()
				} else if attr.Key == "exception.type" {
					errorType = attr.Value.AsString()
				} else if attr.Key == "exception.stacktrace" {
					stack = attr.Value.AsString()
				}
			}
			if message != "" || errorType != "" || stack != "" {
				return ErrorInfo{Message: message, Type: errorType, Stack: stack}
			}
		}
	}

	// Fallback to span attributes
	attrs := s.Attributes()
	isError := s.Status().Code == codes.Error

	message = getStringAttribute(attrs, "exception.message")
	if message == "" {
		message = getStringAttribute(attrs, "http.error_message")
	}
	if message == "" {
		message = getStringAttribute(attrs, "db.response.status_code")
	}
	if message == "" && isError {
		message = getStringAttribute(attrs, "otel.status_description")
	}
	if message == "" && isError {
		message = s.Status().Description
	}

	errorType = getStringAttribute(attrs, "exception.type")
	if errorType == "" {
		errorType = getStringAttribute(attrs, "error.type")
	}
	if errorType == "" {
		errorType = getStringAttribute(attrs, "http.error_name")
	}

	stack = getStringAttribute(attrs, "exception.stacktrace")

	return ErrorInfo{Message: message, Type: errorType, Stack: stack}
}

// GetSpanIDs returns the trace ID and span ID for a span as hex strings
func GetSpanIDs(s sdktrace.ReadOnlySpan) (traceID, spanID string) {
	ctx := s.SpanContext()
	return ctx.TraceID().String(), ctx.SpanID().String()
}

// GetParentSpanID returns the parent span ID as a hex string, or empty string if there is no parent
func GetParentSpanID(s sdktrace.ReadOnlySpan) string {
	if s.Parent().IsValid() {
		return s.Parent().SpanID().String()
	}
	return ""
}

// CreateHTTPServerObservation creates an HTTP server observation from a span
func CreateHTTPServerObservation(s sdktrace.ReadOnlySpan, routeHash, traceID, spanID string) *HttpServerObservation {
	attrs := s.Attributes()
	path := ExtractHTTPPath(attrs)

	status := int(otelattrs.HTTPResponseStatusCode.Int(attributeIntGetter(attrs)))
	if status == 0 {
		status = 200
	}

	duration := spanDurationToHrTime(s)
	timestamp := spanStartTimeToHrTime(s)

	obs := &HttpServerObservation{
		Type:      "http-server",
		Subject:   routeHash,
		SpanID:    spanID,
		TraceID:   traceID,
		Timestamp: timestamp,
		Path:      path,
		Status:    status,
		Duration:  duration,
	}

	if httpVersion := otelattrs.NetworkProtocolVersion.String(attributeGetter(attrs)); httpVersion != "" {
		obs.HttpVersion = &httpVersion
	}
	if userAgent := otelattrs.UserAgentOriginal.String(attributeGetter(attrs)); userAgent != "" {
		obs.UserAgent = &userAgent
	}
	if reqBytes := otelattrs.HTTPRequestBodySize.Int(attributeIntGetter(attrs)); reqBytes > 0 {
		obs.RequestBytes = &reqBytes
	}
	if respBytes := otelattrs.HTTPResponseBodySize.Int(attributeIntGetter(attrs)); respBytes > 0 {
		obs.ResponseBytes = &respBytes
	}

	errInfo := ExtractErrorInfo(s)
	if errInfo.Message != "" {
		obs.ErrorMessage = &errInfo.Message
	}
	if errInfo.Type != "" {
		obs.ErrorType = &errInfo.Type
	}
	if errInfo.Stack != "" {
		obs.Stack = &errInfo.Stack
	}

	return obs
}

// CreateHTTPClientObservation creates an HTTP client observation from a span
func CreateHTTPClientObservation(s sdktrace.ReadOnlySpan, requestHash, path, method, traceID, spanID string) *HttpClientObservation {
	attrs := s.Attributes()
	duration := spanDurationToHrTime(s)
	timestamp := spanStartTimeToHrTime(s)

	obs := &HttpClientObservation{
		Type:      "http-client",
		Subject:   requestHash,
		SpanID:    spanID,
		TraceID:   traceID,
		Timestamp: timestamp,
		Path:      path,
		Method:    method,
		Duration:  duration,
	}

	if status := otelattrs.HTTPResponseStatusCode.Int(attributeIntGetter(attrs)); status > 0 {
		statusInt := int(status)
		obs.Status = &statusInt
	}
	if httpVersion := otelattrs.NetworkProtocolVersion.String(attributeGetter(attrs)); httpVersion != "" {
		obs.HttpVersion = &httpVersion
	}
	if reqBytes := otelattrs.HTTPRequestBodySize.Int(attributeIntGetter(attrs)); reqBytes > 0 {
		obs.RequestBytes = &reqBytes
	}
	if respBytes := otelattrs.HTTPResponseBodySize.Int(attributeIntGetter(attrs)); respBytes > 0 {
		obs.ResponseBytes = &respBytes
	}

	errInfo := ExtractErrorInfo(s)
	if errInfo.Message != "" {
		obs.ErrorMessage = &errInfo.Message
	}
	if errInfo.Type != "" {
		obs.ErrorType = &errInfo.Type
	}
	if errInfo.Stack != "" {
		obs.Stack = &errInfo.Stack
	}

	return obs
}
