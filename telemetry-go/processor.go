package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// SQL database systems that support SQL queries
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

type observedDatabaseQuery struct {
	hash  string
	query string
}

type interactionSet struct {
	httpRequest   *observedHttpRequest
	dbConnections []observedDatabaseConnection
	dbQueries     []observedDatabaseQuery
}

// ProcessorOption is a functional option for configuring the Processor
type ProcessorOption func(*Processor)

// WithLogger sets a custom logger for the processor
func WithLogger(logger *slog.Logger) ProcessorOption {
	return func(p *Processor) {
		p.logger = logger
	}
}

// WithDebug enables debug logging (equivalent to passing a logger with Debug level)
func WithDebug() ProcessorOption {
	return func(p *Processor) {
		// Create a simple debug logger if none is set
		if p.logger == nil {
			p.logger = slog.Default()
		}
	}
}

// Processor implements the OpenTelemetry SpanProcessor interface
type Processor struct {
	connection *WebSocketConnection
	logger     *slog.Logger

	mu                    sync.RWMutex
	observedServices      []observedService
	observedDatabases     []observedDatabase
	observedHttpServices  []observedHttpService
	observedInteractions  map[string]map[string]*interactionSet
	observationsSeq       int
}

// NewProcessor creates a new comprehend.dev span processor
func NewProcessor(organization, token string, opts ...ProcessorOption) *Processor {
	p := &Processor{
		observedServices:     []observedService{},
		observedDatabases:    []observedDatabase{},
		observedHttpServices: []observedHttpService{},
		observedInteractions: make(map[string]map[string]*interactionSet),
		observationsSeq:      1,
	}

	// Apply options
	for _, opt := range opts {
		opt(p)
	}

	// Create WebSocket connection
	p.connection = NewWebSocketConnection(organization, token, p.logger)

	return p
}

// OnStart is called when a span starts (no-op for this processor)
func (p *Processor) OnStart(parent context.Context, s sdktrace.ReadWriteSpan) {
	// No-op
}

// OnEnd is called when a span ends - this is where we process the span
func (p *Processor) OnEnd(s sdktrace.ReadOnlySpan) {
	currentService := p.discoverService(s)
	if currentService == nil {
		return
	}

	attrs := s.Attributes()

	// Process based on span kind
	if s.SpanKind() == trace.SpanKindServer {
		// Server span - check if it's an HTTP route
		httpRoute := getStringAttribute(attrs, "http.route")
		httpMethod := getStringAttribute(attrs, "http.method")
		if httpRoute != "" && httpMethod != "" {
			p.processHTTPRoute(currentService, httpRoute, httpMethod, s)
		}
	} else if s.SpanKind() == trace.SpanKindClient {
		// Client span - check if it's an HTTP request
		httpURL := getStringAttribute(attrs, "http.url")
		if httpURL != "" {
			p.processHttpRequest(currentService, httpURL, s)
		}
	}

	// Check for database operations
	dbSystem := getStringAttribute(attrs, "db.system")
	if dbSystem != "" {
		p.processDatabaseOperation(currentService, s)
	}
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
	// Extract service info using span analyzer
	serviceInfo := ExtractServiceInfo(s)
	if serviceInfo == nil {
		return nil
	}

	p.mu.RLock()
	// Look for existing service
	for i := range p.observedServices {
		svc := &p.observedServices[i]
		if svc.hash == serviceInfo.Hash {
			p.mu.RUnlock()
			return svc
		}
	}
	p.mu.RUnlock()

	// New service - create it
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

	// Send message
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

	return &p.observedServices[len(p.observedServices)-1]
}

func (p *Processor) processHTTPRoute(service *observedService, route, method string, s sdktrace.ReadOnlySpan) {
	p.mu.Lock()

	// Find or create HTTP route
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
		newRoute := observedHTTPRoute{
			method: method,
			route:  route,
			hash:   hash,
		}
		service.httpRoutes = append(service.httpRoutes, newRoute)
		observedRoute = &service.httpRoutes[len(service.httpRoutes)-1]

		// Send entity message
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

	// Create observation using span analyzer
	obs := CreateHTTPServerObservation(s, routeHash)

	p.ingestMessage(&ObservationMessage{
		Event:        "observations",
		Seq:          p.nextObservationSeq(),
		Observations: []interface{}{obs},
	})
}

func (p *Processor) processHttpRequest(currentService *observedService, urlStr string, s sdktrace.ReadOnlySpan) {
	// Extract HTTP client info using span analyzer
	clientInfo := ExtractHTTPClientInfo(s)
	if clientInfo == nil {
		return
	}

	p.mu.Lock()

	// Find or create HTTP service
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

	// Get or create interaction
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

	// Extract path and method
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

	// Create observation using span analyzer
	obs := CreateHTTPClientObservation(s, reqHash, path, method)

	p.ingestMessage(&ObservationMessage{
		Event:        "observations",
		Seq:          p.nextObservationSeq(),
		Observations: []interface{}{obs},
	})
}

func (p *Processor) processDatabaseOperation(currentService *observedService, s sdktrace.ReadOnlySpan) {
	// Extract database info using span analyzer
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

	// Find or create connection interaction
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

	p.mu.Unlock()

	// Process SQL query if applicable
	if sqlDbSystems[dbInfo.System] {
		if dbInfo.Statement != "" {
			p.processSQLQuery(currentService, observedDB, dbInfo.Statement, s)
		}
	}
}

func (p *Processor) processSQLQuery(service *observedService, db *observedDatabase, statement string, s sdktrace.ReadOnlySpan) {
	queryInfo := AnalyzeSQL(statement)

	p.mu.Lock()
	interactions := p.getInteractions(service.hash, db.hash)

	var queryInteraction *observedDatabaseQuery
	for i := range interactions.dbQueries {
		if interactions.dbQueries[i].query == queryInfo.NormalizedQuery {
			queryInteraction = &interactions.dbQueries[i]
			break
		}
	}

	if queryInteraction == nil {
		queryHash := hashIDString(fmt.Sprintf("db-query:%s:%s:%s", service.hash, db.hash, queryInfo.NormalizedQuery))
		newQuery := observedDatabaseQuery{
			hash:  queryHash,
			query: queryInfo.NormalizedQuery,
		}
		interactions.dbQueries = append(interactions.dbQueries, newQuery)
		queryInteraction = &interactions.dbQueries[len(interactions.dbQueries)-1]

		msg := &NewObservedDatabaseQueryMessage{
			Event: "new-interaction",
			Type:  "db-query",
			Hash:  queryHash,
			From:  service.hash,
			To:    db.hash,
			Query: queryInfo.PresentableQuery,
		}

		// Add table operations
		if selects := getTablesWithOperation(queryInfo.TableOperations, "SELECT"); len(selects) > 0 {
			msg.Selects = &selects
		}
		if inserts := getTablesWithOperation(queryInfo.TableOperations, "INSERT"); len(inserts) > 0 {
			msg.Inserts = &inserts
		}
		if updates := getTablesWithOperation(queryInfo.TableOperations, "UPDATE"); len(updates) > 0 {
			msg.Updates = &updates
		}
		if deletes := getTablesWithOperation(queryInfo.TableOperations, "DELETE"); len(deletes) > 0 {
			msg.Deletes = &deletes
		}

		p.mu.Unlock()
		p.ingestMessage(msg)
		p.mu.Lock()
	}

	queryHash := queryInteraction.hash
	p.mu.Unlock()

	// Create observation using span analyzer
	obs := CreateDatabaseQueryObservation(s, queryHash)

	p.ingestMessage(&ObservationMessage{
		Event:        "observations",
		Seq:          p.nextObservationSeq(),
		Observations: []interface{}{obs},
	})
}

func (p *Processor) getInteractions(from, to string) *interactionSet {
	if p.observedInteractions[from] == nil {
		p.observedInteractions[from] = make(map[string]*interactionSet)
	}
	if p.observedInteractions[from][to] == nil {
		p.observedInteractions[from][to] = &interactionSet{
			httpRequest:   nil,
			dbConnections: []observedDatabaseConnection{},
			dbQueries:     []observedDatabaseQuery{},
		}
	}
	return p.observedInteractions[from][to]
}

func (p *Processor) ingestMessage(msg interface{}) {
	p.connection.SendMessage(msg)
}

func (p *Processor) nextObservationSeq() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	seq := p.observationsSeq
	p.observationsSeq++
	return seq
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

func parseDatabaseConnectionString(conn string) *databaseConnectionInfo {
	// Try URL-style parsing first
	if parsed, err := url.Parse(conn); err == nil && parsed.Scheme != "" {
		user := parsed.User.Username()
		host := parsed.Hostname()
		port := parsed.Port()
		dbName := strings.TrimPrefix(parsed.Path, "/")

		// Scrub credentials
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

	// Reconstruct scrubbed connection string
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

func getTablesWithOperation(tableOps map[string][]string, operation string) []string {
	result := []string{}
	opUpper := strings.ToUpper(operation)
	for table, ops := range tableOps {
		for _, op := range ops {
			if strings.ToUpper(op) == opUpper {
				result = append(result, table)
				break
			}
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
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
	for _, attr := range attrs {
		if string(attr.Key) == key {
			return attr.Value.AsString()
		}
	}
	return ""
}
