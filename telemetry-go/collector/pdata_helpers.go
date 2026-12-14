package collector

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"

	telemetry "github.com/comprehend-dev/sdks/telemetry-go"
	"github.com/comprehend-dev/sdks/telemetry-go/internal/otelattrs"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

// extractServiceInfoFromPdata extracts service information from pdata resource attributes
func extractServiceInfoFromPdata(resourceAttrs pcommon.Map) *telemetry.ServiceInfo {
	name := getPdataStringAttributeFromMap(resourceAttrs, "service.name")
	if name == "" {
		return nil
	}

	namespace := getPdataStringAttributeFromMap(resourceAttrs, "service.namespace")
	environment := otelattrs.DeploymentEnvironment(pdataAttributeGetter(resourceAttrs))

	idString := "service:" + name + ":" + namespace + ":" + environment
	hash := hashIDString(idString)

	return &telemetry.ServiceInfo{
		Name:        name,
		Namespace:   namespace,
		Environment: environment,
		Hash:        hash,
	}
}

// extractHTTPClientInfoFromPdata extracts HTTP client information from a pdata span
func extractHTTPClientInfoFromPdata(span ptrace.Span) *telemetry.HTTPClientInfo {
	urlStr := otelattrs.URLFull.String(pdataAttributeGetter(span.Attributes()))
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

	return &telemetry.HTTPClientInfo{
		Protocol: protocol,
		Host:     host,
		Port:     portNum,
		Hash:     hash,
	}
}

// extractDatabaseInfoFromPdata extracts database information from a pdata span
func extractDatabaseInfoFromPdata(span ptrace.Span) *telemetry.DatabaseInfo {
	system := otelattrs.System(pdataAttributeGetter(span.Attributes()))
	if system == "" {
		return nil
	}

	rawConnection := getPdataStringAttribute(span.Attributes(), "db.connection_string")
	var host, port, name, user string

	if rawConnection != "" {
		parsed := parseDatabaseConnectionString(rawConnection)
		host = parsed.host
		port = parsed.port
		name = parsed.name
		user = parsed.user
	} else {
		host = getPdataStringAttribute(span.Attributes(), "server.address")
		if host == "" {
			host = getPdataStringAttribute(span.Attributes(), "net.peer.name")
		}
		if host == "" {
			host = getPdataStringAttribute(span.Attributes(), "net.peer.ip")
		}
		if serverPort := getPdataInt64Attribute(span.Attributes(), "server.port"); serverPort > 0 {
			port = strconv.FormatInt(serverPort, 10)
		} else if peerPort := getPdataInt64Attribute(span.Attributes(), "net.peer.port"); peerPort > 0 {
			port = strconv.FormatInt(peerPort, 10)
		}
		name = getPdataStringAttribute(span.Attributes(), "db.namespace")
		if name == "" {
			name = getPdataStringAttribute(span.Attributes(), "db.name")
		}
	}

	portNum := 0
	if port != "" {
		portNum, _ = strconv.Atoi(port)
	}

	idString := "database:" + system + ":" + host + ":" + port + ":" + name
	hash := hashIDString(idString)

	statement := otelattrs.Statement(pdataAttributeGetter(span.Attributes()))

	return &telemetry.DatabaseInfo{
		System:    system,
		Host:      host,
		Port:      portNum,
		Name:      name,
		User:      user,
		Statement: statement,
		Hash:      hash,
	}
}

// extractHTTPPathFromPdata extracts the HTTP path from pdata span attributes
func extractHTTPPathFromPdata(attrs pcommon.Map) string {
	if target := otelattrs.URLPath.String(pdataAttributeGetter(attrs)); target != "" {
		if parsed, err := url.Parse(target); err == nil {
			return parsed.Path
		}
		return target
	}

	if urlStr := otelattrs.URLFull.String(pdataAttributeGetter(attrs)); urlStr != "" {
		if parsed, err := url.Parse(urlStr); err == nil {
			return parsed.Path
		}
	}

	return "/"
}

// createHTTPServerObservationFromPdata creates an HTTP server observation from a pdata span
func createHTTPServerObservationFromPdata(span ptrace.Span, routeHash, traceID, spanID string) *telemetry.HttpServerObservation {
	attrs := span.Attributes()
	path := extractHTTPPathFromPdata(attrs)

	status := int(otelattrs.HTTPResponseStatusCode.Int(pdataAttributeIntGetter(attrs)))
	if status == 0 {
		status = 200
	}

	duration := spanDurationToHrTime(span)
	timestamp := spanStartTimeToHrTime(span)

	obs := &telemetry.HttpServerObservation{
		Type:      "http-server",
		Subject:   routeHash,
		SpanID:    spanID,
		TraceID:   traceID,
		Timestamp: timestamp,
		Path:      path,
		Status:    status,
		Duration:  duration,
	}

	if httpVersion := otelattrs.NetworkProtocolVersion.String(pdataAttributeGetter(attrs)); httpVersion != "" {
		obs.HttpVersion = &httpVersion
	}
	if userAgent := otelattrs.UserAgentOriginal.String(pdataAttributeGetter(attrs)); userAgent != "" {
		obs.UserAgent = &userAgent
	}
	if reqBytes := otelattrs.HTTPRequestBodySize.Int(pdataAttributeIntGetter(attrs)); reqBytes > 0 {
		obs.RequestBytes = &reqBytes
	}
	if respBytes := otelattrs.HTTPResponseBodySize.Int(pdataAttributeIntGetter(attrs)); respBytes > 0 {
		obs.ResponseBytes = &respBytes
	}

	errInfo := extractErrorInfoFromPdata(span)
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

// createHTTPClientObservationFromPdata creates an HTTP client observation from a pdata span
func createHTTPClientObservationFromPdata(span ptrace.Span, requestHash, path, method, traceID, spanID string) *telemetry.HttpClientObservation {
	attrs := span.Attributes()
	duration := spanDurationToHrTime(span)
	timestamp := spanStartTimeToHrTime(span)

	obs := &telemetry.HttpClientObservation{
		Type:      "http-client",
		Subject:   requestHash,
		SpanID:    spanID,
		TraceID:   traceID,
		Timestamp: timestamp,
		Path:      path,
		Method:    method,
		Duration:  duration,
	}

	if status := otelattrs.HTTPResponseStatusCode.Int(pdataAttributeIntGetter(attrs)); status > 0 {
		statusInt := int(status)
		obs.Status = &statusInt
	}
	if httpVersion := otelattrs.NetworkProtocolVersion.String(pdataAttributeGetter(attrs)); httpVersion != "" {
		obs.HttpVersion = &httpVersion
	}
	if reqBytes := otelattrs.HTTPRequestBodySize.Int(pdataAttributeIntGetter(attrs)); reqBytes > 0 {
		obs.RequestBytes = &reqBytes
	}
	if respBytes := otelattrs.HTTPResponseBodySize.Int(pdataAttributeIntGetter(attrs)); respBytes > 0 {
		obs.ResponseBytes = &respBytes
	}

	errInfo := extractErrorInfoFromPdata(span)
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

// extractErrorInfoFromPdata extracts error information from a pdata span
func extractErrorInfoFromPdata(span ptrace.Span) telemetry.ErrorInfo {
	var message, errorType, stack string

	events := span.Events()
	for i := 0; i < events.Len(); i++ {
		event := events.At(i)
		if event.Name() == "exception" {
			event.Attributes().Range(func(k string, v pcommon.Value) bool {
				switch k {
				case "exception.message":
					message = v.AsString()
				case "exception.type":
					errorType = v.AsString()
				case "exception.stacktrace":
					stack = v.AsString()
				}
				return true
			})
			if message != "" || errorType != "" || stack != "" {
				return telemetry.ErrorInfo{Message: message, Type: errorType, Stack: stack}
			}
		}
	}

	attrs := span.Attributes()
	isError := span.Status().Code() == ptrace.StatusCodeError

	message = getPdataStringAttributeFromMap(attrs, "exception.message")
	if message == "" {
		message = getPdataStringAttributeFromMap(attrs, "http.error_message")
	}
	if message == "" {
		message = getPdataStringAttributeFromMap(attrs, "db.response.status_code")
	}
	if message == "" && isError {
		message = getPdataStringAttributeFromMap(attrs, "otel.status_description")
	}
	if message == "" && isError {
		message = span.Status().Message()
	}

	errorType = getPdataStringAttributeFromMap(attrs, "exception.type")
	if errorType == "" {
		errorType = getPdataStringAttributeFromMap(attrs, "error.type")
	}
	if errorType == "" {
		errorType = getPdataStringAttributeFromMap(attrs, "http.error_name")
	}

	stack = getPdataStringAttributeFromMap(attrs, "exception.stacktrace")

	return telemetry.ErrorInfo{Message: message, Type: errorType, Stack: stack}
}

// getPdataSpanIDs returns the trace ID and span ID for a pdata span as hex strings
func getPdataSpanIDs(span ptrace.Span) (traceID, spanID string) {
	return span.TraceID().String(), span.SpanID().String()
}

// getPdataParentSpanID returns the parent span ID as a hex string, or empty string if there is no parent
func getPdataParentSpanID(span ptrace.Span) string {
	parentID := span.ParentSpanID()
	if parentID.IsEmpty() {
		return ""
	}
	return parentID.String()
}

// spanDurationToHrTime converts pdata span duration to HrTime
func spanDurationToHrTime(span ptrace.Span) telemetry.HrTime {
	nanos := span.EndTimestamp().AsTime().Sub(span.StartTimestamp().AsTime()).Nanoseconds()
	seconds := nanos / 1e9
	remainingNanos := nanos % 1e9
	return telemetry.HrTime{seconds, remainingNanos}
}

// spanStartTimeToHrTime converts pdata span start time to HrTime
func spanStartTimeToHrTime(span ptrace.Span) telemetry.HrTime {
	nanos := span.StartTimestamp().AsTime().UnixNano()
	seconds := nanos / 1e9
	remainingNanos := nanos % 1e9
	return telemetry.HrTime{seconds, remainingNanos}
}

// getPdataStringAttribute gets a string attribute from pdata attributes
// pdataAttributeGetter adapts span attributes for reading by otelattrs.
func pdataAttributeGetter(attrs pcommon.Map) otelattrs.Getter {
	return func(key string) string { return getPdataStringAttribute(attrs, key) }
}

// pdataAttributeIntGetter adapts span attributes for reading integers by otelattrs.
func pdataAttributeIntGetter(attrs pcommon.Map) otelattrs.IntGetter {
	return func(key string) int64 { return getPdataInt64Attribute(attrs, key) }
}

func getPdataStringAttribute(attrs pcommon.Map, key string) string {
	if val, ok := attrs.Get(key); ok {
		return val.AsString()
	}
	return ""
}

// getPdataStringAttributeFromMap gets a string attribute from a pdata map
func getPdataStringAttributeFromMap(attrs pcommon.Map, key string) string {
	if val, ok := attrs.Get(key); ok {
		return val.AsString()
	}
	return ""
}

// getPdataInt64Attribute gets an int64 attribute from pdata attributes
func getPdataInt64Attribute(attrs pcommon.Map, key string) int64 {
	if val, ok := attrs.Get(key); ok {
		return val.Int()
	}
	return 0
}

// parseDatabaseConnectionString parses a database connection string
type databaseConnectionInfo struct {
	user string
	host string
	port string
	name string
}

func parseDatabaseConnectionString(conn string) *databaseConnectionInfo {
	if parsed, err := url.Parse(conn); err == nil && parsed.Scheme != "" {
		return &databaseConnectionInfo{
			user: parsed.User.Username(),
			host: parsed.Hostname(),
			port: parsed.Port(),
			name: strings.TrimPrefix(parsed.Path, "/"),
		}
	}

	parts := strings.Split(conn, ";")
	kv := make(map[string]string)

	for _, part := range parts {
		split := strings.SplitN(part, "=", 2)
		if len(split) == 2 {
			key := strings.ToLower(strings.TrimSpace(split[0]))
			value := strings.TrimSpace(split[1])
			kv[key] = value
		}
	}

	user := ""
	if u := kv["user id"]; u != "" {
		user = u
	} else if u := kv["uid"]; u != "" {
		user = u
	}

	host := ""
	if h := kv["server"]; h != "" {
		host = h
	} else if h := kv["data source"]; h != "" {
		host = h
	} else if h := kv["address"]; h != "" {
		host = h
	}

	port := kv["port"]

	name := ""
	if n := kv["database"]; n != "" {
		name = n
	} else if n := kv["initial catalog"]; n != "" {
		name = n
	}

	return &databaseConnectionInfo{
		user: user,
		host: host,
		port: port,
		name: name,
	}
}

// getServiceSubjectFromPdataResource computes the service hash from pdata resource attributes
func getServiceSubjectFromPdataResource(resource pcommon.Resource) string {
	attrs := resource.Attributes()
	name := getPdataStringAttributeFromMap(attrs, "service.name")
	if name == "" {
		return ""
	}
	namespace := getPdataStringAttributeFromMap(attrs, "service.namespace")
	environment := otelattrs.DeploymentEnvironment(pdataAttributeGetter(attrs))
	idString := "service:" + name + ":" + namespace + ":" + environment
	hash := sha256.Sum256([]byte(idString))
	return hex.EncodeToString(hash[:])
}

// pdataTimestampToHrTime converts a pcommon.Timestamp (nanoseconds) to HrTime
func pdataTimestampToHrTime(ts pcommon.Timestamp) telemetry.HrTime {
	nanos := int64(ts)
	return telemetry.HrTime{nanos / 1e9, nanos % 1e9}
}

// pdataNumberValue returns the numeric value of a NumberDataPoint as float64
func pdataNumberValue(dp pmetric.NumberDataPoint) float64 {
	switch dp.ValueType() {
	case pmetric.NumberDataPointValueTypeInt:
		return float64(dp.IntValue())
	case pmetric.NumberDataPointValueTypeDouble:
		return dp.DoubleValue()
	}
	return 0
}

// pdataAttrsToMap converts pcommon.Map to map[string]AttributeType with optional key filtering
func pdataAttrsToMap(attrs pcommon.Map, filterKeys []string) map[string]telemetry.AttributeType {
	result := make(map[string]telemetry.AttributeType)
	attrs.Range(func(k string, v pcommon.Value) bool {
		if filterKeys != nil {
			found := false
			for _, fk := range filterKeys {
				if fk == k {
					found = true
					break
				}
			}
			if !found {
				return true
			}
		}
		result[k] = v.AsString()
		return true
	})
	return result
}
