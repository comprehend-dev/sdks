package telemetry

import (
	"net/url"
	"strconv"
	"strings"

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
	System     string
	Host       string
	Port       int
	Name       string
	Connection string
	User       string
	Statement  string
	Hash       string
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
	environment := getStringAttributeFromSet(attrs, "deployment.environment")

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
	method := getStringAttribute(attrs, "http.method")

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
	if target := getStringAttribute(attrs, "http.target"); target != "" {
		if parsed, err := url.Parse(target); err == nil {
			return parsed.Path
		}
		return target
	}

	// Try http.url
	if urlStr := getStringAttribute(attrs, "http.url"); urlStr != "" {
		if parsed, err := url.Parse(urlStr); err == nil {
			return parsed.Path
		}
	}

	return "/"
}

// ExtractHTTPClientInfo extracts HTTP client information from a client span
func ExtractHTTPClientInfo(s sdktrace.ReadOnlySpan) *HTTPClientInfo {
	attrs := s.Attributes()
	urlStr := getStringAttribute(attrs, "http.url")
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
	system := getStringAttribute(attrs, "db.system")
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
			scrubbed: "",
			user:     "",
			host:     getStringAttribute(attrs, "server.address"),
			port:     "",
			name:     getStringAttribute(attrs, "db.namespace"),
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

	statement := getStringAttribute(attrs, "db.statement")

	return &DatabaseInfo{
		System:     system,
		Host:       parsed.host,
		Port:       portNum,
		Name:       parsed.name,
		Connection: parsed.scrubbed,
		User:       parsed.user,
		Statement:  statement,
		Hash:       hash,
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

// CreateHTTPServerObservation creates an HTTP server observation from a span
func CreateHTTPServerObservation(s sdktrace.ReadOnlySpan, routeHash string) *HttpServerObservation {
	attrs := s.Attributes()
	path := ExtractHTTPPath(attrs)

	status := int(getInt64Attribute(attrs, "http.status_code"))
	if status == 0 {
		status = 200
	}

	duration := spanDurationToHrTime(s)
	timestamp := spanStartTimeToHrTime(s)

	obs := &HttpServerObservation{
		Type:      "http-server",
		Subject:   routeHash,
		Timestamp: timestamp,
		Path:      path,
		Status:    status,
		Duration:  duration,
	}

	// Optional fields
	if httpVersion := getStringAttribute(attrs, "http.flavor"); httpVersion != "" {
		obs.HttpVersion = &httpVersion
	}
	if userAgent := getStringAttribute(attrs, "http.user_agent"); userAgent != "" {
		obs.UserAgent = &userAgent
	}
	if reqBytes := getInt64Attribute(attrs, "http.request_content_length"); reqBytes > 0 {
		obs.RequestBytes = &reqBytes
	}
	if respBytes := getInt64Attribute(attrs, "http.response_content_length"); respBytes > 0 {
		obs.ResponseBytes = &respBytes
	}

	// Extract error info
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
func CreateHTTPClientObservation(s sdktrace.ReadOnlySpan, requestHash, path, method string) *HttpClientObservation {
	attrs := s.Attributes()
	duration := spanDurationToHrTime(s)
	timestamp := spanStartTimeToHrTime(s)

	obs := &HttpClientObservation{
		Type:      "http-client",
		Subject:   requestHash,
		Timestamp: timestamp,
		Path:      path,
		Method:    method,
		Duration:  duration,
	}

	// Optional fields
	if status := getInt64Attribute(attrs, "http.status_code"); status > 0 {
		statusInt := int(status)
		obs.Status = &statusInt
	}
	if httpVersion := getStringAttribute(attrs, "http.flavor"); httpVersion != "" {
		obs.HttpVersion = &httpVersion
	}
	if reqBytes := getInt64Attribute(attrs, "http.request_content_length"); reqBytes > 0 {
		obs.RequestBytes = &reqBytes
	}
	if respBytes := getInt64Attribute(attrs, "http.response_content_length"); respBytes > 0 {
		obs.ResponseBytes = &respBytes
	}

	// Extract error info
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

// CreateDatabaseQueryObservation creates a database query observation from a span
func CreateDatabaseQueryObservation(s sdktrace.ReadOnlySpan, queryHash string) *DatabaseQueryObservation {
	attrs := s.Attributes()
	duration := spanDurationToHrTime(s)
	timestamp := spanStartTimeToHrTime(s)

	obs := &DatabaseQueryObservation{
		Type:      "db-query",
		Subject:   queryHash,
		Timestamp: timestamp,
		Duration:  duration,
	}

	// Optional fields
	if returnedRows := getInt64Attribute(attrs, "db.response.returned_rows"); returnedRows > 0 {
		obs.ReturnedRows = &returnedRows
	} else if sqlRows := getInt64Attribute(attrs, "db.sql.rows"); sqlRows > 0 {
		obs.ReturnedRows = &sqlRows
	}

	// Extract error info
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
