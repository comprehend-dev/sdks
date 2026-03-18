package telemetry

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	ingestionEndpoint = "wss://ingestion.comprehend.dev"
	reconnectDelay    = 1 * time.Second
)

// contextStartRequest is queued through messageChan to trigger a context-start send.
// Building the message at processing time (not at creation time) ensures we always
// use the current ingestionID, even if a reconnect happened between queuing and sending.
type contextStartRequest struct {
	serviceEntityHash string
}

// WebSocketConnection manages the WebSocket connection to the ingestion service
type WebSocketConnection struct {
	organization         string
	token                string
	logger               *slog.Logger
	onAuthorized         func(*InitAck)
	onCustomMetricChange func([]CustomMetricSpecification)

	// Connection state
	mu              sync.RWMutex
	conn            *websocket.Conn
	authorized      bool
	shouldReconnect bool
	ctx             context.Context
	cancel          context.CancelFunc

	// wMu serializes all writes to conn. Gorilla websocket requires a single
	// concurrent writer; both messageSender and the reconnect-replay path in
	// readMessages can call sendRaw, so we need this mutex.
	wMu sync.Mutex

	// Sequence counter (atomic)
	seqCounter int64

	// Ingestion ID (UUID, regenerated on each connection)
	ingestionID string

	// Process contexts per service (set when each service is first discovered).
	// Stored as a map so we can replay all of them on reconnect.
	processContexts map[string]*processContextState

	// Unacknowledged entity and interaction messages by hash
	unacknowledgedObserved map[string]interface{}

	// Seq-keyed queues for different message types
	unacknowledgedObservations map[int]interface{}
	unacknowledgedTimeseries   map[int]interface{}
	unacknowledgedCumulative   map[int]interface{}
	unacknowledgedTraceSpans   map[int]interface{}
	unacknowledgedDbQueries    map[int]interface{}

	messageChan chan interface{} // Buffered channel for sending messages
}

type processContextState struct {
	serviceEntityHash string
	resources         map[string]AttributeType
}

// WebSocketConnectionOptions configures the WebSocket connection
type WebSocketConnectionOptions struct {
	Logger               *slog.Logger
	OnAuthorized         func(*InitAck)
	OnCustomMetricChange func([]CustomMetricSpecification)
}

// NewWebSocketConnection creates a new WebSocket connection
func NewWebSocketConnection(organization, token string, opts WebSocketConnectionOptions) *WebSocketConnection {
	ctx, cancel := context.WithCancel(context.Background())

	wsc := &WebSocketConnection{
		organization:               organization,
		token:                      token,
		logger:                     opts.Logger,
		onAuthorized:               opts.OnAuthorized,
		onCustomMetricChange:       opts.OnCustomMetricChange,
		shouldReconnect:            true,
		ctx:                        ctx,
		cancel:                     cancel,
		ingestionID:                uuid.New().String(),
		processContexts:            make(map[string]*processContextState),
		unacknowledgedObserved:     make(map[string]interface{}),
		unacknowledgedObservations: make(map[int]interface{}),
		unacknowledgedTimeseries:   make(map[int]interface{}),
		unacknowledgedCumulative:   make(map[int]interface{}),
		unacknowledgedTraceSpans:   make(map[int]interface{}),
		unacknowledgedDbQueries:    make(map[int]interface{}),
		messageChan:                make(chan interface{}, 100),
	}

	go wsc.connect()
	go wsc.messageSender()

	return wsc
}

// NextSeq returns the next sequence number (thread-safe)
func (wsc *WebSocketConnection) NextSeq() int {
	return int(atomic.AddInt64(&wsc.seqCounter, 1))
}

// SetProcessContext stores the process context for a service and queues a
// context-start message through the normal send channel. Queuing through the
// channel (rather than sending directly) ensures the context-start is ordered
// correctly before any entity or observation messages enqueued immediately after.
func (wsc *WebSocketConnection) SetProcessContext(serviceEntityHash string, resources map[string]AttributeType) {
	wsc.mu.Lock()
	wsc.processContexts[serviceEntityHash] = &processContextState{
		serviceEntityHash: serviceEntityHash,
		resources:         resources,
	}
	wsc.mu.Unlock()

	wsc.SendMessage(&contextStartRequest{serviceEntityHash: serviceEntityHash})
}

func (wsc *WebSocketConnection) log(msg string, args ...any) {
	if wsc.logger != nil {
		wsc.logger.Debug(msg, args...)
	}
}

func (wsc *WebSocketConnection) connect() {
	for {
		select {
		case <-wsc.ctx.Done():
			return
		default:
		}

		webSocketURL := ingestionEndpoint + "/" + wsc.organization + "/observations"
		wsc.log("Attempting to connect", "url", webSocketURL)

		conn, _, err := websocket.DefaultDialer.Dial(webSocketURL, nil)
		if err != nil {
			wsc.log("Failed to connect", "error", err)
			time.Sleep(reconnectDelay)
			continue
		}

		wsc.mu.Lock()
		wsc.conn = conn
		wsc.ingestionID = uuid.New().String() // New ID for each connection
		wsc.mu.Unlock()

		wsc.onOpen()
		wsc.readMessages()

		// Connection closed, cleanup
		wsc.mu.Lock()
		wsc.conn = nil
		wsc.authorized = false
		shouldReconnect := wsc.shouldReconnect
		wsc.mu.Unlock()

		if !shouldReconnect {
			wsc.log("Connection closed, not reconnecting")
			return
		}

		wsc.log("Connection closed, reconnecting...")
		time.Sleep(reconnectDelay)
	}
}

func (wsc *WebSocketConnection) onOpen() {
	wsc.log("WebSocket connected. Sending init/auth message.")
	initMsg := NewInitMessage(wsc.token)
	wsc.sendRaw(initMsg)
}

func (wsc *WebSocketConnection) readMessages() {
	wsc.mu.RLock()
	conn := wsc.conn
	wsc.mu.RUnlock()

	if conn == nil {
		return
	}

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			wsc.log("Error reading message", "error", err)
			return
		}
		wsc.onMessage(data)
	}
}

func (wsc *WebSocketConnection) onMessage(data []byte) {
	var msg map[string]interface{}
	if err := json.Unmarshal(data, &msg); err != nil {
		wsc.log("Error parsing message from server", "error", err)
		return
	}

	msgType, ok := msg["type"].(string)
	if !ok {
		wsc.log("Message missing type field")
		return
	}

	switch msgType {
	case "ack-authorized":
		// Parse the full InitAck to get custom metrics
		var ack InitAck
		if err := json.Unmarshal(data, &ack); err != nil {
			wsc.log("Error parsing ack-authorized message", "error", err)
			return
		}

		wsc.mu.Lock()
		wsc.authorized = true
		wsc.mu.Unlock()

		wsc.log("Authorization acknowledged by server.")

		if wsc.onAuthorized != nil {
			wsc.onAuthorized(&ack)
		}

		// Replay in order: all process contexts first, then entities, then data.
		// Contexts are replayed with fresh seq/timestamp/ingestionID so they
		// correctly identify the new connection session to the backend.
		wsc.sendAllContextStarts()

		// Replay unacknowledged entities and interactions
		wsc.mu.RLock()
		observed := make([]interface{}, 0, len(wsc.unacknowledgedObserved))
		for _, m := range wsc.unacknowledgedObserved {
			observed = append(observed, m)
		}
		// Collect all seq-keyed queues
		observations := snapshotIntMap(wsc.unacknowledgedObservations)
		timeseries := snapshotIntMap(wsc.unacknowledgedTimeseries)
		cumulative := snapshotIntMap(wsc.unacknowledgedCumulative)
		traceSpans := snapshotIntMap(wsc.unacknowledgedTraceSpans)
		dbQueries := snapshotIntMap(wsc.unacknowledgedDbQueries)
		wsc.mu.RUnlock()

		for _, m := range observed {
			wsc.sendRaw(m)
		}
		for _, m := range observations {
			wsc.sendRaw(m)
		}
		for _, m := range timeseries {
			wsc.sendRaw(m)
		}
		for _, m := range cumulative {
			wsc.sendRaw(m)
		}
		for _, m := range traceSpans {
			wsc.sendRaw(m)
		}
		for _, m := range dbQueries {
			wsc.sendRaw(m)
		}

	case "ack-observed":
		if hash, ok := msg["hash"].(string); ok {
			wsc.mu.Lock()
			delete(wsc.unacknowledgedObserved, hash)
			wsc.mu.Unlock()
		}

	case "ack-observations":
		if seq, ok := msg["seq"].(float64); ok {
			wsc.mu.Lock()
			delete(wsc.unacknowledgedObservations, int(seq))
			wsc.mu.Unlock()
		}

	case "ack-context":
		if seq, ok := msg["seq"].(float64); ok {
			wsc.log("Context acknowledged", "seq", int(seq))
		}

	case "ack-tracespans":
		if seq, ok := msg["seq"].(float64); ok {
			wsc.mu.Lock()
			delete(wsc.unacknowledgedTraceSpans, int(seq))
			wsc.mu.Unlock()
		}

	case "ack-db-query":
		if seq, ok := msg["seq"].(float64); ok {
			wsc.mu.Lock()
			delete(wsc.unacknowledgedDbQueries, int(seq))
			wsc.mu.Unlock()
		}

	case "ack-timeseries":
		if seq, ok := msg["seq"].(float64); ok {
			wsc.mu.Lock()
			delete(wsc.unacknowledgedTimeseries, int(seq))
			wsc.mu.Unlock()
		}

	case "ack-cumulative":
		if seq, ok := msg["seq"].(float64); ok {
			wsc.mu.Lock()
			delete(wsc.unacknowledgedCumulative, int(seq))
			wsc.mu.Unlock()
		}

	case "custom-metric-change":
		var change CustomMetricChange
		if err := json.Unmarshal(data, &change); err != nil {
			wsc.log("Error parsing custom-metric-change message", "error", err)
			return
		}
		if wsc.onCustomMetricChange != nil {
			wsc.onCustomMetricChange(change.CustomMetrics)
		}
	}
}

// sendAllContextStarts sends a fresh context-start for every known service.
// Called during reconnect replay, before replaying entities and data.
// Runs in the readMessages goroutine; wMu serializes writes against messageSender.
func (wsc *WebSocketConnection) sendAllContextStarts() {
	wsc.mu.RLock()
	contexts := make([]*processContextState, 0, len(wsc.processContexts))
	for _, ctx := range wsc.processContexts {
		contexts = append(contexts, ctx)
	}
	ingestionID := wsc.ingestionID
	wsc.mu.RUnlock()

	for _, ctx := range contexts {
		contextMsg := &StartProcessContextMessage{
			Event:             "context-start",
			Seq:               wsc.NextSeq(),
			Timestamp:         hrTimeNow(),
			IngestionID:       ingestionID,
			Type:              "process",
			ServiceEntityHash: ctx.serviceEntityHash,
			Resources:         ctx.resources,
		}
		wsc.sendRaw(contextMsg)
	}
}

// sendRaw marshals and writes a message directly to the WebSocket connection.
// wMu ensures only one goroutine writes at a time (gorilla websocket requires
// a single concurrent writer).
func (wsc *WebSocketConnection) sendRaw(message interface{}) {
	wsc.mu.RLock()
	conn := wsc.conn
	wsc.mu.RUnlock()

	if conn == nil {
		return
	}

	data, err := json.Marshal(message)
	if err != nil {
		wsc.log("Error marshaling message", "error", err)
		return
	}

	wsc.wMu.Lock()
	defer wsc.wMu.Unlock()
	if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
		wsc.log("Error sending message", "error", err)
	}
}

func (wsc *WebSocketConnection) messageSender() {
	for {
		select {
		case <-wsc.ctx.Done():
			return
		case msg := <-wsc.messageChan:
			wsc.handleSendMessage(msg)
		}
	}
}

func (wsc *WebSocketConnection) handleSendMessage(message interface{}) {
	wsc.mu.RLock()
	authorized := wsc.authorized
	wsc.mu.RUnlock()

	switch msg := message.(type) {
	case *contextStartRequest:
		// Build the context-start message at processing time so it uses the
		// current ingestionID (which changes on each reconnect).
		wsc.mu.RLock()
		ctx := wsc.processContexts[msg.serviceEntityHash]
		ingestionID := wsc.ingestionID
		wsc.mu.RUnlock()

		if ctx == nil {
			return
		}
		contextMsg := &StartProcessContextMessage{
			Event:             "context-start",
			Seq:               wsc.NextSeq(),
			Timestamp:         hrTimeNow(),
			IngestionID:       ingestionID,
			Type:              "process",
			ServiceEntityHash: ctx.serviceEntityHash,
			Resources:         ctx.resources,
		}
		// Context messages are not stored in an unacknowledged queue —
		// replay regenerates them fresh from processContexts.
		if authorized {
			wsc.sendRaw(contextMsg)
		}

	case *NewObservedServiceMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *NewObservedHttpRouteMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *NewObservedDatabaseMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *NewObservedHttpServiceMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *NewObservedHttpRequestMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *NewObservedDatabaseConnectionMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *ObservationMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObservations[msg.Seq] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *TraceSpansMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedTraceSpans[msg.Seq] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *DatabaseQueryMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedDbQueries[msg.Seq] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *TimeSeriesMetricsMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedTimeseries[msg.Seq] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	case *CumulativeMetricsMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedCumulative[msg.Seq] = msg
		wsc.mu.Unlock()
		if authorized {
			wsc.sendRaw(msg)
		}
	}
}

// SendMessage queues a message to be sent to the server
func (wsc *WebSocketConnection) SendMessage(message interface{}) {
	select {
	case wsc.messageChan <- message:
	case <-wsc.ctx.Done():
	}
}

// Close gracefully closes the WebSocket connection
func (wsc *WebSocketConnection) Close() error {
	wsc.mu.Lock()
	wsc.shouldReconnect = false
	conn := wsc.conn
	wsc.mu.Unlock()

	wsc.cancel()

	if conn != nil {
		return conn.Close()
	}

	return nil
}

// hrTimeNow returns the current time as an HrTime
func hrTimeNow() HrTime {
	nanos := time.Now().UnixNano()
	return HrTime{nanos / 1e9, nanos % 1e9}
}

// snapshotIntMap returns a slice of all values from a map[int]interface{}
func snapshotIntMap(m map[int]interface{}) []interface{} {
	result := make([]interface{}, 0, len(m))
	for _, v := range m {
		result = append(result, v)
	}
	return result
}
