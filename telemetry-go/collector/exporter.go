package collector

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"

	telemetry "github.com/comprehend-dev/sdks/telemetry-go"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/exporter"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

// SQL database systems that support SQL queries (sent to server for analysis)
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

type interactionSet struct {
	httpRequest   *observedHttpRequest
	dbConnections []observedDatabaseConnection
}

// comprehendExporter implements the collector's trace and metrics exporter
type comprehendExporter struct {
	config     *Config
	logger     *slog.Logger
	connection *telemetry.WebSocketConnection

	mu                    sync.RWMutex
	observedServices      []observedService
	observedDatabases     []observedDatabase
	observedHttpServices  []observedHttpService
	observedInteractions  map[string]map[string]*interactionSet
	spanObservationSpecs  []telemetry.CustomMetricSpecification
	customTimeSeriesSpecs []telemetry.CustomMetricSpecification
	customCumulativeSpecs []telemetry.CustomMetricSpecification
}

// newExporter creates a new comprehend.dev exporter
func newExporter(cfg *Config, set exporter.Settings) (*comprehendExporter, error) {
	logger := slog.Default()

	exp := &comprehendExporter{
		config:               cfg,
		logger:               logger,
		observedServices:     []observedService{},
		observedDatabases:    []observedDatabase{},
		observedHttpServices: []observedHttpService{},
		observedInteractions: make(map[string]map[string]*interactionSet),
	}

	return exp, nil
}

// start initializes the exporter
func (e *comprehendExporter) start(ctx context.Context, host component.Host) error {
	endpoint := e.config.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}

	e.connection = telemetry.NewWebSocketConnection(
		e.config.Organization,
		string(e.config.Token),
		telemetry.WebSocketConnectionOptions{
			Logger: e.logger,
			OnAuthorized: func(ack *telemetry.InitAck) {
				e.distributeCustomMetrics(ack.CustomMetrics)
			},
			OnCustomMetricChange: func(specs []telemetry.CustomMetricSpecification) {
				e.distributeCustomMetrics(specs)
			},
		},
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

// distributeCustomMetrics distributes server-provided specs to the appropriate categories
func (e *comprehendExporter) distributeCustomMetrics(specs []telemetry.CustomMetricSpecification) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.spanObservationSpecs = nil
	e.customTimeSeriesSpecs = nil
	e.customCumulativeSpecs = nil
	for _, spec := range specs {
		switch spec.Type {
		case "span":
			e.spanObservationSpecs = append(e.spanObservationSpecs, spec)
		case "timeseries":
			e.customTimeSeriesSpecs = append(e.customTimeSeriesSpecs, spec)
		case "cumulative":
			e.customCumulativeSpecs = append(e.customCumulativeSpecs, spec)
		}
	}
}

// pushMetrics processes and exports metric data
func (e *comprehendExporter) pushMetrics(ctx context.Context, md pmetric.Metrics) error {
	for i := 0; i < md.ResourceMetrics().Len(); i++ {
		rm := md.ResourceMetrics().At(i)

		// Register the service and queue a context-start before any metrics for
		// this resource. discoverServiceFromResource queues: new-entity (if new),
		// then context-start (if new) — both through messageChan, so they are
		// ordered before the metric messages enqueued below.
		svc := e.discoverServiceFromResource(rm.Resource().Attributes())
		if svc == nil {
			continue
		}
		serviceSubject := svc.hash

		for j := 0; j < rm.ScopeMetrics().Len(); j++ {
			sm := rm.ScopeMetrics().At(j)
			for k := 0; k < sm.Metrics().Len(); k++ {
				metric := sm.Metrics().At(k)
				name := metric.Name()
				unit := metric.Unit()

				// Skip histograms
				if metric.Type() == pmetric.MetricTypeHistogram ||
					metric.Type() == pmetric.MetricTypeExponentialHistogram {
					continue
				}

				// Check well-known gauge metrics
				if telemetry.KnownGaugeMetrics[name] && serviceSubject != "" {
					e.sendPdataTimeSeriesData(serviceSubject, name, unit, metric, nil)
					continue
				}

				// Check well-known cumulative metrics
				if telemetry.KnownCumulativeMetrics[name] && serviceSubject != "" {
					e.sendPdataCumulativeData(serviceSubject, name, unit, metric, nil)
					continue
				}

				// Check custom timeseries specs
				e.mu.RLock()
				tsSpecs := e.customTimeSeriesSpecs
				cumSpecs := e.customCumulativeSpecs
				e.mu.RUnlock()

				for _, spec := range tsSpecs {
					if spec.ID == name {
						e.sendPdataTimeSeriesData(spec.Subject, name, unit, metric, spec.Attributes)
						break
					}
				}
				for _, spec := range cumSpecs {
					if spec.ID == name {
						e.sendPdataCumulativeData(spec.Subject, name, unit, metric, spec.Attributes)
						break
					}
				}
			}
		}
	}
	return nil
}

func (e *comprehendExporter) sendPdataTimeSeriesData(subject, name, unit string, metric pmetric.Metric, filterAttrs []string) {
	var points []telemetry.TimeSeriesDataPoint
	switch metric.Type() {
	case pmetric.MetricTypeGauge:
		dps := metric.Gauge().DataPoints()
		for i := 0; i < dps.Len(); i++ {
			dp := dps.At(i)
			points = append(points, telemetry.TimeSeriesDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  pdataTimestampToHrTime(dp.Timestamp()),
				Value:      pdataNumberValue(dp),
				Unit:       unit,
				Attributes: pdataAttrsToMap(dp.Attributes(), filterAttrs),
			})
		}
	case pmetric.MetricTypeSum:
		dps := metric.Sum().DataPoints()
		for i := 0; i < dps.Len(); i++ {
			dp := dps.At(i)
			points = append(points, telemetry.TimeSeriesDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  pdataTimestampToHrTime(dp.Timestamp()),
				Value:      pdataNumberValue(dp),
				Unit:       unit,
				Attributes: pdataAttrsToMap(dp.Attributes(), filterAttrs),
			})
		}
	}
	if len(points) > 0 {
		e.connection.SendMessage(&telemetry.TimeSeriesMetricsMessage{
			Event: "timeseries",
			Seq:   e.connection.NextSeq(),
			Data:  points,
		})
	}
}

func (e *comprehendExporter) sendPdataCumulativeData(subject, name, unit string, metric pmetric.Metric, filterAttrs []string) {
	var points []telemetry.CumulativeDataPoint
	switch metric.Type() {
	case pmetric.MetricTypeSum:
		dps := metric.Sum().DataPoints()
		for i := 0; i < dps.Len(); i++ {
			dp := dps.At(i)
			points = append(points, telemetry.CumulativeDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  pdataTimestampToHrTime(dp.Timestamp()),
				Value:      pdataNumberValue(dp),
				Unit:       unit,
				Attributes: pdataAttrsToMap(dp.Attributes(), filterAttrs),
			})
		}
	case pmetric.MetricTypeGauge:
		dps := metric.Gauge().DataPoints()
		for i := 0; i < dps.Len(); i++ {
			dp := dps.At(i)
			points = append(points, telemetry.CumulativeDataPoint{
				Subject:    subject,
				Type:       name,
				Timestamp:  pdataTimestampToHrTime(dp.Timestamp()),
				Value:      pdataNumberValue(dp),
				Unit:       unit,
				Attributes: pdataAttrsToMap(dp.Attributes(), filterAttrs),
			})
		}
	}
	if len(points) > 0 {
		e.connection.SendMessage(&telemetry.CumulativeMetricsMessage{
			Event: "cumulative",
			Seq:   e.connection.NextSeq(),
			Data:  points,
		})
	}
}

// processSpan processes a single pdata span
func (e *comprehendExporter) processSpan(span ptrace.Span, resourceAttrs pcommon.Map) {
	currentService := e.discoverService(span, resourceAttrs)
	if currentService == nil {
		return
	}

	if span.Kind() == ptrace.SpanKindServer {
		httpRoute := getPdataStringAttribute(span.Attributes(), "http.route")
		httpMethod := getPdataStringAttribute(span.Attributes(), "http.method")
		if httpRoute != "" && httpMethod != "" {
			e.processHTTPRoute(currentService, httpRoute, httpMethod, span)
		}
	} else if span.Kind() == ptrace.SpanKindClient {
		httpURL := getPdataStringAttribute(span.Attributes(), "http.url")
		if httpURL != "" {
			e.processHttpRequest(currentService, httpURL, span)
		}
	}

	dbSystem := getPdataStringAttribute(span.Attributes(), "db.system")
	if dbSystem != "" {
		e.processDatabaseOperation(currentService, span)
	}

	// Report trace span for every span
	e.reportTraceSpan(span)

	// Check custom span observation matching
	e.checkCustomSpanMatching(span)
}

// discoverServiceFromResource registers a service if not already known and
// queues a context-start for it. Called by both the trace and metrics paths so
// that every resource batch is preceded by its context-start on the wire.
// Returns nil if the resource has no service.name.
func (e *comprehendExporter) discoverServiceFromResource(resourceAttrs pcommon.Map) *observedService {
	serviceInfo := extractServiceInfoFromPdata(resourceAttrs)
	if serviceInfo == nil {
		return nil
	}

	// Fast path: service already registered.
	e.mu.RLock()
	for i := range e.observedServices {
		svc := &e.observedServices[i]
		if svc.hash == serviceInfo.Hash {
			e.mu.RUnlock()
			return svc
		}
	}
	e.mu.RUnlock()

	// Slow path: register a new service (double-checked under write lock).
	e.mu.Lock()
	for i := range e.observedServices {
		svc := &e.observedServices[i]
		if svc.hash == serviceInfo.Hash {
			e.mu.Unlock()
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
	e.mu.Unlock()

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
	// Queue: new-entity first, then context-start.
	// Both go through messageChan so messageSender sends them in this order,
	// before any observations or metrics enqueued by the caller.
	e.ingestMessage(msg)
	resources := flattenPdataAttributes(resourceAttrs)
	e.connection.SetProcessContext(serviceInfo.Hash, resources)

	e.mu.RLock()
	defer e.mu.RUnlock()
	return &e.observedServices[len(e.observedServices)-1]
}

// discoverService registers the service from a span's resource and returns it.
func (e *comprehendExporter) discoverService(span ptrace.Span, resourceAttrs pcommon.Map) *observedService {
	return e.discoverServiceFromResource(resourceAttrs)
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
		newRoute := observedHTTPRoute{method: method, route: route, hash: hash}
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

	traceID, spanID := getPdataSpanIDs(span)
	obs := createHTTPServerObservationFromPdata(span, routeHash, traceID, spanID)
	e.ingestMessage(&telemetry.ObservationMessage{
		Event:        "observations",
		Seq:          e.connection.NextSeq(),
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

	traceID, spanID := getPdataSpanIDs(span)
	obs := createHTTPClientObservationFromPdata(span, reqHash, path, method, traceID, spanID)
	e.ingestMessage(&telemetry.ObservationMessage{
		Event:        "observations",
		Seq:          e.connection.NextSeq(),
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

	dbHash := observedDB.hash
	e.mu.Unlock()

	// For SQL databases, send raw query to server for analysis
	if sqlDbSystems[dbInfo.System] && dbInfo.Statement != "" {
		attrs := span.Attributes()
		duration := spanDurationToHrTime(span)
		timestamp := spanStartTimeToHrTime(span)
		traceID, spanID := getPdataSpanIDs(span)

		var returnedRows *int64
		if rr := getPdataInt64Attribute(attrs, "db.response.returned_rows"); rr > 0 {
			returnedRows = &rr
		} else if rr := getPdataInt64Attribute(attrs, "db.sql.rows"); rr > 0 {
			returnedRows = &rr
		}

		errInfo := extractErrorInfoFromPdata(span)
		dbQueryMsg := &telemetry.DatabaseQueryMessage{
			Event:        "db-query",
			Seq:          e.connection.NextSeq(),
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
		e.ingestMessage(dbQueryMsg)
	}
}

// reportTraceSpan sends trace span identity and parent relationship
func (e *comprehendExporter) reportTraceSpan(span ptrace.Span) {
	traceID, spanID := getPdataSpanIDs(span)
	parentSpanID := getPdataParentSpanID(span)
	traceSpanMsg := &telemetry.TraceSpansMessage{
		Event: "tracespans",
		Seq:   e.connection.NextSeq(),
		Data: []telemetry.TraceSpan{{
			Trace:     traceID,
			Span:      spanID,
			Parent:    parentSpanID,
			Name:      span.Name(),
			Timestamp: spanStartTimeToHrTime(span),
		}},
	}
	e.ingestMessage(traceSpanMsg)
}

// checkCustomSpanMatching checks if the span matches any custom span observation rules
func (e *comprehendExporter) checkCustomSpanMatching(span ptrace.Span) {
	e.mu.RLock()
	specs := e.spanObservationSpecs
	e.mu.RUnlock()

	for _, spec := range specs {
		if spec.Rule == nil {
			continue
		}
		if matchPdataSpanRule(span, *spec.Rule) {
			traceID, spanID := getPdataSpanIDs(span)
			errInfo := extractErrorInfoFromPdata(span)

			collectedAttrs := make(map[string]telemetry.AttributeType)
			span.Attributes().Range(func(k string, v pcommon.Value) bool {
				collectedAttrs[k] = v.AsString()
				return true
			})

			obs := &telemetry.CustomObservation{
				Type:       "custom",
				Subject:    spec.Subject,
				ID:         spec.Subject,
				SpanID:     spanID,
				TraceID:    traceID,
				Timestamp:  spanStartTimeToHrTime(span),
				Duration:   spanDurationToHrTime(span),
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

			e.ingestMessage(&telemetry.ObservationMessage{
				Event:        "observations",
				Seq:          e.connection.NextSeq(),
				Observations: []interface{}{obs},
			})
		}
	}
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
		}
	}
	return e.observedInteractions[from][to]
}

// ingestMessage sends a message via the WebSocket connection
func (e *comprehendExporter) ingestMessage(msg interface{}) {
	e.connection.SendMessage(msg)
}

// Helper functions

func hashIDString(idString string) string {
	hash := sha256.Sum256([]byte(idString))
	return hex.EncodeToString(hash[:])
}


// flattenPdataAttributes converts pdata resource attributes to a flat string map
func flattenPdataAttributes(attrs pcommon.Map) map[string]telemetry.AttributeType {
	result := make(map[string]telemetry.AttributeType)
	attrs.Range(func(k string, v pcommon.Value) bool {
		result[k] = v.AsString()
		return true
	})
	return result
}

// matchPdataSpanRule evaluates a SpanMatcherRule against a pdata span
func matchPdataSpanRule(span ptrace.Span, rule telemetry.SpanMatcherRule) bool {
	switch rule.Kind {
	case "type":
		kindMap := map[string]ptrace.SpanKind{
			"client":   ptrace.SpanKindClient,
			"server":   ptrace.SpanKindServer,
			"internal": ptrace.SpanKindInternal,
		}
		return span.Kind() == kindMap[rule.Value]
	case "attribute-present":
		_, ok := span.Attributes().Get(rule.Key)
		return ok
	case "attribute-absent":
		_, ok := span.Attributes().Get(rule.Key)
		return !ok
	case "attribute-equals":
		v, ok := span.Attributes().Get(rule.Key)
		return ok && v.AsString() == rule.Value
	case "attribute-not-equals":
		v, ok := span.Attributes().Get(rule.Key)
		return !ok || v.AsString() != rule.Value
	case "all":
		for _, r := range rule.Rules {
			if !matchPdataSpanRule(span, r) {
				return false
			}
		}
		return true
	case "any":
		for _, r := range rule.Rules {
			if matchPdataSpanRule(span, r) {
				return true
			}
		}
		return false
	}
	return false
}
