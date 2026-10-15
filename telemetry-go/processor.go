package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// SQL database systems that support SQL queries (sent to server for analysis)
var sqlDbSystems = map[string]bool{
	"mysql": true, "postgresql": true, "mssql": true, "oracle": true,
	"db2": true, "sqlite": true, "hsqldb": true, "h2": true,
	"informix": true, "cockroachdb": true, "redshift": true,
	"tidb": true, "trino": true, "greenplum": true, "clickhouse": true,
}

// Internal structs for tracking observed entities

type observedService struct {
	name        string
	namespace   string
	environment string
	hash        string
	httpRoutes  []observedHTTPRoute
}

type observedHTTPRoute struct {
	method string
	route  string
	hash   string
}

type observedDatabase struct {
	system     string
	connection string
	host       string
	port       int
	name       string
	hash       string
}

type observedHttpService struct {
	protocol string
	host     string
	port     int
	hash     string
}

type observedHttpRequest struct {
	hash string
}

type observedDatabaseConnection struct {
	hash       string
	connection string
	user       string
}

type interactionSet struct {
	httpRequest   *observedHttpRequest
	dbConnections []observedDatabaseConnection
}

// Processor implements the OpenTelemetry SpanProcessor interface
type Processor struct {
	connection *WebSocketConnection

	mu                   sync.RWMutex
	observedServices     []observedService
	observedDatabases    []observedDatabase
	observedHttpServices []observedHttpService
	observedInteractions map[string]map[string]*interactionSet
	spanObservationSpecs []CustomMetricSpecification
}

// newProcessor creates a new Processor using the given WebSocket connection.
// Use ComprehendSDK.SpanProcessor() to obtain a Processor instance.
func newProcessor(connection *WebSocketConnection) *Processor {
	return &Processor{
		connection:           connection,
		observedServices:     []observedService{},
		observedDatabases:    []observedDatabase{},
		observedHttpServices: []observedHttpService{},
		observedInteractions: make(map[string]map[string]*interactionSet),
	}
}

// UpdateCustomMetrics updates the custom span observation rules received from the server.
func (p *Processor) UpdateCustomMetrics(specs []CustomMetricSpecification) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.spanObservationSpecs = nil
	for _, s := range specs {
		if s.Type == "span" {
			p.spanObservationSpecs = append(p.spanObservationSpecs, s)
		}
	}
}

// OnStart is called when a span starts (no-op for this processor)
func (p *Processor) OnStart(parent context.Context, s sdktrace.ReadWriteSpan) {}

// OnEnd is called when a span ends - this is where we process the span
func (p *Processor) OnEnd(s sdktrace.ReadOnlySpan) {
	currentService := p.discoverService(s)
	if currentService == nil {
		return
	}

	attrs := s.Attributes()

	if s.SpanKind() == trace.SpanKindServer {
		httpRoute := getStringAttribute(attrs, "http.route")
		httpMethod := getStringAttribute(attrs, "http.method")
		if httpRoute != "" && httpMethod != "" {
			p.processHTTPRoute(currentService, httpRoute, httpMethod, s)
		}
	} else if s.SpanKind() == trace.SpanKindClient {
		httpURL := getStringAttribute(attrs, "http.url")
		if httpURL != "" {
			p.processHttpRequest(currentService, httpURL, s)
		}
	}

	dbSystem := getStringAttribute(attrs, "db.system")
	if dbSystem != "" {
		p.processDatabaseOperation(currentService, s)
	}

	// Report trace span for every span
	p.reportTraceSpan(s)

	// Check custom span observation matching
	p.checkCustomSpanMatching(s)
}

// Shutdown gracefully shuts down the processor
func (p *Processor) Shutdown(ctx context.Context) error {
	if p.connection != nil {
		return p.connection.Close()
	}
	return nil
}

// ForceFlush is a no-op for this processor
func (p *Processor) ForceFlush(ctx context.Context) error {
	return nil
}

func (p *Processor) discoverService(s sdktrace.ReadOnlySpan) *observedService {
	serviceInfo := ExtractServiceInfo(s)
	if serviceInfo == nil {
		return nil
	}

	p.mu.RLock()
	for i := range p.observedServices {
		svc := &p.observedServices[i]
		if svc.hash == serviceInfo.Hash {
			p.mu.RUnlock()
			return svc
		}
	}
	p.mu.RUnlock()

	p.mu.Lock()
	defer p.mu.Unlock()

	// Double-check after acquiring write lock
	for i := range p.observedServices {
		svc := &p.observedServices[i]
		if svc.hash == serviceInfo.Hash {
			return svc
		}
	}

	newService := observedService{
		name:        serviceInfo.Name,
		namespace:   serviceInfo.Namespace,
		environment: serviceInfo.Environment,
		hash:        serviceInfo.Hash,
		httpRoutes:  []observedHTTPRoute{},
	}
	p.observedServices = append(p.observedServices, newService)

	msg := &NewObservedServiceMessage{
		Event: "new-entity",
		Type:  "service",
		Hash:  serviceInfo.Hash,
		Name:  serviceInfo.Name,
	}
	if serviceInfo.Namespace != "" {
		msg.Namespace = &serviceInfo.Namespace
	}
	if serviceInfo.Environment != "" {
		msg.Environment = &serviceInfo.Environment
	}
	p.ingestMessage(msg)

	// Send process context for this service. SetProcessContext queues the
	// context-start through messageChan so it arrives before any observations
	// enqueued immediately after this function returns.
	resources := flattenResourceAttributes(s.Resource().Attributes())
	p.connection.SetProcessContext(serviceInfo.Hash, resources)

	return &p.observedServices[len(p.observedServices)-1]
}

func (p *Processor) processHTTPRoute(service *observedService, route, method string, s sdktrace.ReadOnlySpan) {
	p.mu.Lock()

	var observedRoute *observedHTTPRoute
	for i := range service.httpRoutes {
		if service.httpRoutes[i].route == route && service.httpRoutes[i].method == method {
			observedRoute = &service.httpRoutes[i]
			break
		}
	}

	if observedRoute == nil {
		idString := fmt.Sprintf("http-route:%s:%s:%s", service.hash, method, route)
		hash := hashIDString(idString)
		newRoute := observedHTTPRoute{method: method, route: route, hash: hash}
		service.httpRoutes = append(service.httpRoutes, newRoute)
		observedRoute = &service.httpRoutes[len(service.httpRoutes)-1]

		msg := &NewObservedHttpRouteMessage{
			Event:  "new-entity",
			Type:   "http-route",
			Hash:   hash,
			Parent: service.hash,
			Method: method,
			Route:  route,
		}
		p.mu.Unlock()
		p.ingestMessage(msg)
		p.mu.Lock()
	}

	routeHash := observedRoute.hash
	p.mu.Unlock()

	traceID, spanID := GetSpanIDs(s)
	obs := CreateHTTPServerObservation(s, routeHash, traceID, spanID)
	p.ingestMessage(&ObservationMessage{
		Event:        "observations",
		Seq:          p.connection.NextSeq(),
		Observations: []interface{}{obs},
	})
}

func (p *Processor) processHttpRequest(currentService *observedService, urlStr string, s sdktrace.ReadOnlySpan) {
	clientInfo := ExtractHTTPClientInfo(s)
	if clientInfo == nil {
		return
	}

	p.mu.Lock()

	var httpSvc *observedHttpService
	for i := range p.observedHttpServices {
		svc := &p.observedHttpServices[i]
		if svc.hash == clientInfo.Hash {
			httpSvc = svc
			break
		}
	}

	if httpSvc == nil {
		newSvc := observedHttpService{
			protocol: clientInfo.Protocol,
			host:     clientInfo.Host,
			port:     clientInfo.Port,
			hash:     clientInfo.Hash,
		}
		p.observedHttpServices = append(p.observedHttpServices, newSvc)
		httpSvc = &p.observedHttpServices[len(p.observedHttpServices)-1]

		msg := &NewObservedHttpServiceMessage{
			Event:    "new-entity",
			Type:     "http-service",
			Hash:     clientInfo.Hash,
			Protocol: clientInfo.Protocol,
			Host:     clientInfo.Host,
			Port:     clientInfo.Port,
		}
		p.mu.Unlock()
		p.ingestMessage(msg)
		p.mu.Lock()
	}

	interactions := p.getInteractions(currentService.hash, httpSvc.hash)
	if interactions.httpRequest == nil {
		idString := fmt.Sprintf("http-request:%s:%s", currentService.hash, httpSvc.hash)
		hash := hashIDString(idString)
		interactions.httpRequest = &observedHttpRequest{hash: hash}

		msg := &NewObservedHttpRequestMessage{
			Event: "new-interaction",
			Type:  "http-request",
			Hash:  hash,
			From:  currentService.hash,
			To:    httpSvc.hash,
		}
		p.mu.Unlock()
		p.ingestMessage(msg)
		p.mu.Lock()
	}

	reqHash := interactions.httpRequest.hash
	p.mu.Unlock()

	attrs := s.Attributes()
	parsed, _ := url.Parse(urlStr)
	path := parsed.Path
	if path == "" {
		path = "/"
	}
	method := getStringAttribute(attrs, "http.method")
	if method == "" {
		return
	}

	traceID, spanID := GetSpanIDs(s)
	obs := CreateHTTPClientObservation(s, reqHash, path, method, traceID, spanID)
	p.ingestMessage(&ObservationMessage{
		Event:        "observations",
		Seq:          p.connection.NextSeq(),
		Observations: []interface{}{obs},
	})
}

func (p *Processor) processDatabaseOperation(currentService *observedService, s sdktrace.ReadOnlySpan) {
	dbInfo := ExtractDatabaseInfo(s)
	if dbInfo == nil {
		return
	}

	p.mu.Lock()

	var observedDB *observedDatabase
	for i := range p.observedDatabases {
		if p.observedDatabases[i].hash == dbInfo.Hash {
			observedDB = &p.observedDatabases[i]
			break
		}
	}

	if observedDB == nil {
		newDB := observedDatabase{
			system:     dbInfo.System,
			host:       dbInfo.Host,
			port:       dbInfo.Port,
			name:       dbInfo.Name,
			connection: dbInfo.Connection,
			hash:       dbInfo.Hash,
		}
		p.observedDatabases = append(p.observedDatabases, newDB)
		observedDB = &p.observedDatabases[len(p.observedDatabases)-1]

		msg := &NewObservedDatabaseMessage{
			Event:  "new-entity",
			Type:   "database",
			Hash:   dbInfo.Hash,
			System: dbInfo.System,
		}
		if dbInfo.Name != "" {
			msg.Name = &dbInfo.Name
		}
		if dbInfo.Host != "" {
			msg.Host = &dbInfo.Host
		}
		if dbInfo.Port > 0 {
			msg.Port = &dbInfo.Port
		}
		p.mu.Unlock()
		p.ingestMessage(msg)
		p.mu.Lock()
	}

	interactions := p.getInteractions(currentService.hash, observedDB.hash)
	var connectionInteraction *observedDatabaseConnection
	for i := range interactions.dbConnections {
		if interactions.dbConnections[i].connection == dbInfo.Connection && interactions.dbConnections[i].user == dbInfo.User {
			connectionInteraction = &interactions.dbConnections[i]
			break
		}
	}

	if connectionInteraction == nil {
		connHash := hashIDString(fmt.Sprintf("db-connection:%s:%s:%s:%s", currentService.hash, observedDB.hash, dbInfo.Connection, dbInfo.User))
		newConn := observedDatabaseConnection{
			hash:       connHash,
			connection: dbInfo.Connection,
			user:       dbInfo.User,
		}
		interactions.dbConnections = append(interactions.dbConnections, newConn)
		connectionInteraction = &interactions.dbConnections[len(interactions.dbConnections)-1]

		msg := &NewObservedDatabaseConnectionMessage{
			Event: "new-interaction",
			Type:  "db-connection",
			Hash:  connHash,
			From:  currentService.hash,
			To:    observedDB.hash,
		}
		if dbInfo.Connection != "" {
			msg.Connection = &dbInfo.Connection
		}
		if dbInfo.User != "" {
			msg.User = &dbInfo.User
		}
		p.mu.Unlock()
		p.ingestMessage(msg)
		p.mu.Lock()
	}

	dbHash := observedDB.hash
	p.mu.Unlock()

	// For SQL databases, send raw query to server for analysis
	if sqlDbSystems[dbInfo.System] && dbInfo.Statement != "" {
		attrs := s.Attributes()
		duration := spanDurationToHrTime(s)
		timestamp := spanStartTimeToHrTime(s)
		traceID, spanID := GetSpanIDs(s)

		var returnedRows *int64
		if rr := getInt64Attribute(attrs, "db.response.returned_rows"); rr > 0 {
			returnedRows = &rr
		} else if rr := getInt64Attribute(attrs, "db.sql.rows"); rr > 0 {
			returnedRows = &rr
		}

		errInfo := ExtractErrorInfo(s)
		dbQueryMsg := &DatabaseQueryMessage{
			Event:        "db-query",
			Seq:          p.connection.NextSeq(),
			Query:        dbInfo.Statement,
			From:         currentService.hash,
			To:           dbHash,
			Timestamp:    timestamp,
			Duration:     duration,
			ReturnedRows: returnedRows,
		}
		if traceID != "" {
			dbQueryMsg.TraceID = &traceID
		}
		if spanID != "" {
			dbQueryMsg.SpanID = &spanID
		}
		if errInfo.Message != "" {
			dbQueryMsg.ErrorMessage = &errInfo.Message
		}
		if errInfo.Type != "" {
			dbQueryMsg.ErrorType = &errInfo.Type
		}
		if errInfo.Stack != "" {
			dbQueryMsg.Stack = &errInfo.Stack
		}
		p.ingestMessage(dbQueryMsg)
	}
}

func (p *Processor) reportTraceSpan(s sdktrace.ReadOnlySpan) {
	traceID, spanID := GetSpanIDs(s)
	parentSpanID := GetParentSpanID(s)
	traceSpanMsg := &TraceSpansMessage{
		Event: "tracespans",
		Seq:   p.connection.NextSeq(),
		Data: []TraceSpan{{
			Trace:     traceID,
			Span:      spanID,
			Parent:    parentSpanID,
			Name:      s.Name(),
			Timestamp: spanStartTimeToHrTime(s),
		}},
	}
	p.ingestMessage(traceSpanMsg)
}

func (p *Processor) checkCustomSpanMatching(s sdktrace.ReadOnlySpan) {
	p.mu.RLock()
	specs := p.spanObservationSpecs
	p.mu.RUnlock()

	for _, spec := range specs {
		if spec.Rule == nil {
			continue
		}
		if matchSpanRule(s, *spec.Rule) {
			traceID, spanID := GetSpanIDs(s)
			errInfo := ExtractErrorInfo(s)

			attrs := s.Attributes()
			collectedAttrs := make(map[string]AttributeType)
			for _, kv := range attrs {
				collectedAttrs[string(kv.Key)] = kv.Value.AsString()
			}

			obs := &CustomObservation{
				Type:       "custom",
				Subject:    spec.Subject,
				ID:         spec.Subject,
				SpanID:     spanID,
				TraceID:    traceID,
				Timestamp:  spanStartTimeToHrTime(s),
				Duration:   spanDurationToHrTime(s),
				Attributes: collectedAttrs,
			}
			if errInfo.Message != "" {
				obs.ErrorMessage = &errInfo.Message
			}
			if errInfo.Type != "" {
				obs.ErrorType = &errInfo.Type
			}
			if errInfo.Stack != "" {
				obs.Stack = &errInfo.Stack
			}

			p.ingestMessage(&ObservationMessage{
				Event:        "observations",
				Seq:          p.connection.NextSeq(),
				Observations: []interface{}{obs},
			})
		}
	}
}

func (p *Processor) getInteractions(from, to string) *interactionSet {
	if p.observedInteractions[from] == nil {
		p.observedInteractions[from] = make(map[string]*interactionSet)
	}
	if p.observedInteractions[from][to] == nil {
		p.observedInteractions[from][to] = &interactionSet{
			httpRequest:   nil,
			dbConnections: []observedDatabaseConnection{},
		}
	}
	return p.observedInteractions[from][to]
}

func (p *Processor) ingestMessage(msg interface{}) {
	p.connection.SendMessage(msg)
}

// Helper functions

func hashIDString(idString string) string {
	hash := sha256.Sum256([]byte(idString))
	return hex.EncodeToString(hash[:])
}

type databaseConnectionInfo struct {
	scrubbed string
	user     string
	host     string
	port     string
	name     string
}

const passwordMask = "****"

var (
	// scheme://user:password@host, up to the last @: a password typed in without
	// percent-encoding can hold @, / or #, and masking too much beats leaking the rest
	urlPasswordPattern = regexp.MustCompile(`(?i)^([a-z][a-z0-9+.-]*://[^:@/?#]*):.*@`)
	// password=... in libpq/ADO.NET/ODBC pairs or in a URL's query string; ODBC braces a
	// value that holds a ;
	pairPasswordPattern = regexp.MustCompile(`(?i)\b(password|passwd|pwd)(\s*=\s*)('[^']*'|"[^"]*"|\{[^}]*\}|[^;&\s]*)`)
)

// WithoutPassword masks the password in a database connection string. Drivers report the
// string as it was configured, password included. Keep in step with withoutPassword on the server.
func WithoutPassword(connection string) string {
	connection = urlPasswordPattern.ReplaceAllString(connection, "${1}:"+passwordMask+"@")
	return pairPasswordPattern.ReplaceAllString(connection, "${1}${2}"+passwordMask)
}

func parseDatabaseConnectionString(conn string) *databaseConnectionInfo {
	// Try URL-style parsing first
	if parsed, err := url.Parse(conn); err == nil && parsed.Scheme != "" {
		user := parsed.User.Username()
		host := parsed.Hostname()
		port := parsed.Port()
		dbName := strings.TrimPrefix(parsed.Path, "/")

		parsed.User = nil
		scrubbed := parsed.String()

		return &databaseConnectionInfo{
			scrubbed: scrubbed,
			user:     user,
			host:     host,
			port:     port,
			name:     dbName,
		}
	}

	// Fallback to semicolon-delimited parsing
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

	scrubbedParts := []string{}
	for key, value := range kv {
		if key != "user id" && key != "uid" && key != "password" && key != "pwd" {
			scrubbedParts = append(scrubbedParts, fmt.Sprintf("%s=%s", key, value))
		}
	}
	scrubbed := strings.Join(scrubbedParts, ";")

	return &databaseConnectionInfo{
		scrubbed: scrubbed,
		user:     user,
		host:     host,
		port:     port,
		name:     name,
	}
}

func spanDurationToHrTime(s sdktrace.ReadOnlySpan) HrTime {
	nanos := s.EndTime().Sub(s.StartTime()).Nanoseconds()
	seconds := nanos / 1e9
	remainingNanos := nanos % 1e9
	return HrTime{seconds, remainingNanos}
}

func spanStartTimeToHrTime(s sdktrace.ReadOnlySpan) HrTime {
	nanos := s.StartTime().UnixNano()
	seconds := nanos / 1e9
	remainingNanos := nanos % 1e9
	return HrTime{seconds, remainingNanos}
}

func getStringAttribute(attrs []attribute.KeyValue, key string) string {
	for _, attr := range attrs {
		if string(attr.Key) == key {
			return attr.Value.AsString()
		}
	}
	return ""
}

func getInt64Attribute(attrs []attribute.KeyValue, key string) int64 {
	for _, attr := range attrs {
		if string(attr.Key) == key {
			return attr.Value.AsInt64()
		}
	}
	return 0
}

func getStringAttributeFromSet(attrs []attribute.KeyValue, key string) string {
	return getStringAttribute(attrs, key)
}

func flattenResourceAttributes(attrs []attribute.KeyValue) map[string]AttributeType {
	result := make(map[string]AttributeType)
	for _, kv := range attrs {
		result[string(kv.Key)] = kv.Value.AsString()
	}
	return result
}

// matchSpanRule evaluates a SpanMatcherRule against a span
func matchSpanRule(s sdktrace.ReadOnlySpan, rule SpanMatcherRule) bool {
	attrs := s.Attributes()
	switch rule.Kind {
	case "type":
		kindMap := map[string]trace.SpanKind{
			"client":   trace.SpanKindClient,
			"server":   trace.SpanKindServer,
			"internal": trace.SpanKindInternal,
		}
		return s.SpanKind() == kindMap[rule.Value]
	case "attribute-present":
		for _, attr := range attrs {
			if string(attr.Key) == rule.Key {
				return true
			}
		}
		return false
	case "attribute-absent":
		for _, attr := range attrs {
			if string(attr.Key) == rule.Key {
				return false
			}
		}
		return true
	case "attribute-equals":
		return getStringAttribute(attrs, rule.Key) == rule.Value
	case "attribute-not-equals":
		return getStringAttribute(attrs, rule.Key) != rule.Value
	case "all":
		for _, r := range rule.Rules {
			if !matchSpanRule(s, r) {
				return false
			}
		}
		return true
	case "any":
		for _, r := range rule.Rules {
			if matchSpanRule(s, r) {
				return true
			}
		}
		return false
	}
	return false
}
