package collector

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	telemetry "github.com/comprehend-dev/sdks/telemetry-go"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/exporter"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

// SQL database systems that support SQL queries
var sqlDbSystems = map[string]bool{
	"mysql": true, "postgresql": true, "mssql": true, "oracle": true,
	"db2": true, "sqlite": true, "hsqldb": true, "h2": true,
	"informix": true, "cockroachdb": true, "redshift": true,
	"tidb": true, "trino": true, "greenplum": true, "clickhouse": true,
}

// Internal structs for tracking observed entities (same as processor)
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

// comprehendExporter implements the collector's trace exporter
type comprehendExporter struct {
	config     *Config
	logger     *slog.Logger
	connection *telemetry.WebSocketConnection

	mu                   sync.RWMutex
	observedServices     []observedService
	observedDatabases    []observedDatabase
	observedHttpServices []observedHttpService
	observedInteractions map[string]map[string]*interactionSet
	observationsSeq      int
}

// newExporter creates a new comprehend.dev exporter
func newExporter(cfg *Config, set exporter.Settings) (*comprehendExporter, error) {
	// Create a simple logger (zap to slog is complex, use default for now)
	logger := slog.Default()

	exp := &comprehendExporter{
		config:               cfg,
		logger:               logger,
		observedServices:     []observedService{},
		observedDatabases:    []observedDatabase{},
		observedHttpServices: []observedHttpService{},
		observedInteractions: make(map[string]map[string]*interactionSet),
		observationsSeq:      1,
	}

	return exp, nil
}

// start initializes the exporter
func (e *comprehendExporter) start(ctx context.Context, host component.Host) error {
	endpoint := e.config.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}

	// Create WebSocket connection
	// Note: We need to create a custom connection for the collector
	// because the default WebSocketConnection uses a different endpoint format
	e.connection = telemetry.NewWebSocketConnection(
		e.config.Organization,
		string(e.config.Token),
		e.logger,
	)

	return nil
}

// shutdown stops the exporter
func (e *comprehendExporter) shutdown(ctx context.Context) error {
	if e.connection != nil {
		return e.connection.Close()
	}
	return nil
}

// pushTraces processes and exports trace data
func (e *comprehendExporter) pushTraces(ctx context.Context, td ptrace.Traces) error {
	// Process pdata spans directly
	resourceSpans := td.ResourceSpans()
	for i := 0; i < resourceSpans.Len(); i++ {
		rs := resourceSpans.At(i)
		resource := rs.Resource()
		scopeSpans := rs.ScopeSpans()

		for j := 0; j < scopeSpans.Len(); j++ {
			ss := scopeSpans.At(j)
			spans := ss.Spans()

			for k := 0; k < spans.Len(); k++ {
				span := spans.At(k)
				e.processSpan(span, resource.Attributes())
			}
		}
	}

	return nil
}

// processSpan processes a single pdata span
func (e *comprehendExporter) processSpan(span ptrace.Span, resourceAttrs pcommon.Map) {
	currentService := e.discoverService(span, resourceAttrs)
	if currentService == nil {
		return
	}

	// Process based on span kind
	if span.Kind() == ptrace.SpanKindServer {
		// Server span - check if it's an HTTP route
		httpRoute := getPdataStringAttribute(span.Attributes(), "http.route")
		httpMethod := getPdataStringAttribute(span.Attributes(), "http.method")
		if httpRoute != "" && httpMethod != "" {
			e.processHTTPRoute(currentService, httpRoute, httpMethod, span)
		}
	} else if span.Kind() == ptrace.SpanKindClient {
		// Client span - check if it's an HTTP request
		httpURL := getPdataStringAttribute(span.Attributes(), "http.url")
		if httpURL != "" {
			e.processHttpRequest(currentService, httpURL, span)
		}
	}

	// Check for database operations
	dbSystem := getPdataStringAttribute(span.Attributes(), "db.system")
	if dbSystem != "" {
		e.processDatabaseOperation(currentService, span)
	}
}

// discoverService extracts and tracks service information from pdata
func (e *comprehendExporter) discoverService(span ptrace.Span, resourceAttrs pcommon.Map) *observedService {
	serviceInfo := extractServiceInfoFromPdata(resourceAttrs)
	if serviceInfo == nil {
		return nil
	}

	e.mu.RLock()
	for i := range e.observedServices {
		svc := &e.observedServices[i]
		if svc.hash == serviceInfo.Hash {
			e.mu.RUnlock()
			return svc
		}
	}
	e.mu.RUnlock()

	e.mu.Lock()
	defer e.mu.Unlock()

	// Double-check after acquiring write lock
	for i := range e.observedServices {
		svc := &e.observedServices[i]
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
	e.observedServices = append(e.observedServices, newService)

	msg := &telemetry.NewObservedServiceMessage{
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
	e.ingestMessage(msg)

	return &e.observedServices[len(e.observedServices)-1]
}

// processHTTPRoute processes HTTP server spans
func (e *comprehendExporter) processHTTPRoute(service *observedService, route, method string, span ptrace.Span) {
	e.mu.Lock()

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

		msg := &telemetry.NewObservedHttpRouteMessage{
			Event:  "new-entity",
			Type:   "http-route",
			Hash:   hash,
			Parent: service.hash,
			Method: method,
			Route:  route,
		}
		e.mu.Unlock()
		e.ingestMessage(msg)
		e.mu.Lock()
	}

	routeHash := observedRoute.hash
	e.mu.Unlock()

	obs := createHTTPServerObservationFromPdata(span, routeHash)

	e.ingestMessage(&telemetry.ObservationMessage{
		Event:        "observations",
		Seq:          e.nextObservationSeq(),
		Observations: []interface{}{obs},
	})
}

// processHttpRequest processes HTTP client spans
func (e *comprehendExporter) processHttpRequest(currentService *observedService, urlStr string, span ptrace.Span) {
	clientInfo := extractHTTPClientInfoFromPdata(span)
	if clientInfo == nil {
		return
	}

	e.mu.Lock()

	var httpSvc *observedHttpService
	for i := range e.observedHttpServices {
		svc := &e.observedHttpServices[i]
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
		e.observedHttpServices = append(e.observedHttpServices, newSvc)
		httpSvc = &e.observedHttpServices[len(e.observedHttpServices)-1]

		msg := &telemetry.NewObservedHttpServiceMessage{
			Event:    "new-entity",
			Type:     "http-service",
			Hash:     clientInfo.Hash,
			Protocol: clientInfo.Protocol,
			Host:     clientInfo.Host,
			Port:     clientInfo.Port,
		}
		e.mu.Unlock()
		e.ingestMessage(msg)
		e.mu.Lock()
	}

	interactions := e.getInteractions(currentService.hash, httpSvc.hash)
	if interactions.httpRequest == nil {
		idString := fmt.Sprintf("http-request:%s:%s", currentService.hash, httpSvc.hash)
		hash := hashIDString(idString)
		interactions.httpRequest = &observedHttpRequest{hash: hash}

		msg := &telemetry.NewObservedHttpRequestMessage{
			Event: "new-interaction",
			Type:  "http-request",
			Hash:  hash,
			From:  currentService.hash,
			To:    httpSvc.hash,
		}
		e.mu.Unlock()
		e.ingestMessage(msg)
		e.mu.Lock()
	}

	reqHash := interactions.httpRequest.hash
	e.mu.Unlock()

	attrs := span.Attributes()
	path := extractHTTPPathFromPdata(attrs)
	method := getPdataStringAttribute(attrs, "http.method")
	if method == "" {
		return
	}

	obs := createHTTPClientObservationFromPdata(span, reqHash, path, method)

	e.ingestMessage(&telemetry.ObservationMessage{
		Event:        "observations",
		Seq:          e.nextObservationSeq(),
		Observations: []interface{}{obs},
	})
}

// processDatabaseOperation processes database spans
func (e *comprehendExporter) processDatabaseOperation(currentService *observedService, span ptrace.Span) {
	dbInfo := extractDatabaseInfoFromPdata(span)
	if dbInfo == nil {
		return
	}

	e.mu.Lock()

	var observedDB *observedDatabase
	for i := range e.observedDatabases {
		if e.observedDatabases[i].hash == dbInfo.Hash {
			observedDB = &e.observedDatabases[i]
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
		e.observedDatabases = append(e.observedDatabases, newDB)
		observedDB = &e.observedDatabases[len(e.observedDatabases)-1]

		msg := &telemetry.NewObservedDatabaseMessage{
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
		e.mu.Unlock()
		e.ingestMessage(msg)
		e.mu.Lock()
	}

	interactions := e.getInteractions(currentService.hash, observedDB.hash)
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

		msg := &telemetry.NewObservedDatabaseConnectionMessage{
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
		e.mu.Unlock()
		e.ingestMessage(msg)
		e.mu.Lock()
	}

	e.mu.Unlock()

	if sqlDbSystems[dbInfo.System] {
		if dbInfo.Statement != "" {
			e.processSQLQuery(currentService, observedDB, dbInfo.Statement, span)
		}
	}
}

// processSQLQuery processes SQL query spans
func (e *comprehendExporter) processSQLQuery(service *observedService, db *observedDatabase, statement string, span ptrace.Span) {
	queryInfo := telemetry.AnalyzeSQL(statement)

	e.mu.Lock()
	interactions := e.getInteractions(service.hash, db.hash)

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

		msg := &telemetry.NewObservedDatabaseQueryMessage{
			Event: "new-interaction",
			Type:  "db-query",
			Hash:  queryHash,
			From:  service.hash,
			To:    db.hash,
			Query: queryInfo.PresentableQuery,
		}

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

		e.mu.Unlock()
		e.ingestMessage(msg)
		e.mu.Lock()
	}

	queryHash := queryInteraction.hash
	e.mu.Unlock()

	obs := createDatabaseQueryObservationFromPdata(span, queryHash)

	e.ingestMessage(&telemetry.ObservationMessage{
		Event:        "observations",
		Seq:          e.nextObservationSeq(),
		Observations: []interface{}{obs},
	})
}

// getInteractions retrieves or creates an interaction set
func (e *comprehendExporter) getInteractions(from, to string) *interactionSet {
	if e.observedInteractions[from] == nil {
		e.observedInteractions[from] = make(map[string]*interactionSet)
	}
	if e.observedInteractions[from][to] == nil {
		e.observedInteractions[from][to] = &interactionSet{
			httpRequest:   nil,
			dbConnections: []observedDatabaseConnection{},
			dbQueries:     []observedDatabaseQuery{},
		}
	}
	return e.observedInteractions[from][to]
}

// ingestMessage sends a message via the WebSocket connection
func (e *comprehendExporter) ingestMessage(msg interface{}) {
	e.connection.SendMessage(msg)
}

// nextObservationSeq returns the next observation sequence number
func (e *comprehendExporter) nextObservationSeq() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	seq := e.observationsSeq
	e.observationsSeq++
	return seq
}

// Helper functions

func hashIDString(idString string) string {
	hash := sha256.Sum256([]byte(idString))
	return hex.EncodeToString(hash[:])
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
