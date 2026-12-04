package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	ingestionEndpoint = "wss://ingestion.comprehend.dev"

	maxPendingMessages = 2048
	maxPendingBytes    = 16 * 1024 * 1024

	// Entities and interactions are sent once per process, so one dropped here takes every
	// observation about it with it. They get a store of their own that telemetry cannot push them
	// out of; its bound only guards against something absurd.
	maxPendingObserved      = 10_000
	maxPendingObservedBytes = 4 * 1024 * 1024

	// A close after this long on an authorized connection starts the backoff over.
	stableConnection = 30 * time.Second
)

// reconnectDelay is how long to wait before reconnect attempt `attempt` (0 for the first):
// doubling up to a cap, and half of it random, so hosts that lost the connection together do not
// all come back at once. A refused key or init waits much longer: retrying soon cannot change the
// answer. Still not longer than ten minutes, since a broken ingestion refuses too, and hosts should
// be back soon after it is fixed.
func reconnectDelay(attempt int, closeCode int, random func() float64) time.Duration {
	base, maxDelay := time.Second, time.Minute
	if closeCode == websocket.ClosePolicyViolation || closeCode == websocket.CloseProtocolError {
		base, maxDelay = time.Minute, 10*time.Minute
	}
	delay := time.Duration(math.Min(float64(maxDelay), float64(base)*math.Pow(2, float64(min(attempt, 20)))))
	return delay/2 + time.Duration(random()*float64(delay/2))
}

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
	authorizedAt    time.Time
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

	// Everything sent and not acked yet, except contexts: those are started afresh on each connection.
	// Entities and interactions are replayed first, so they come before the observations about them.
	pendingObserved *pendingMessages
	pending         *pendingMessages
	droppedObserved int
	droppedPending  int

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
	wsc := newWebSocketConnection(organization, token, opts)

	go wsc.connect()
	go wsc.messageSender()

	return wsc
}

// newWebSocketConnection builds the connection without starting it, for tests.
func newWebSocketConnection(organization, token string, opts WebSocketConnectionOptions) *WebSocketConnection {
	ctx, cancel := context.WithCancel(context.Background())
	return &WebSocketConnection{
		organization:         organization,
		token:                token,
		logger:               opts.Logger,
		onAuthorized:         opts.OnAuthorized,
		onCustomMetricChange: opts.OnCustomMetricChange,
		shouldReconnect:      true,
		ctx:                  ctx,
		cancel:               cancel,
		ingestionID:          uuid.New().String(),
		processContexts:      make(map[string]*processContextState),
		pendingObserved:      newPendingMessages(maxPendingObserved, maxPendingObservedBytes),
		pending:              newPendingMessages(maxPendingMessages, maxPendingBytes),
		messageChan:          make(chan interface{}, 100),
	}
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
	attempt := 0
	for {
		select {
		case <-wsc.ctx.Done():
			return
		default:
		}

		webSocketURL := ingestionEndpoint + "/" + wsc.organization + "/observations"
		wsc.log("Attempting to connect", "url", webSocketURL)

		closeCode := 0
		conn, _, err := websocket.DefaultDialer.Dial(webSocketURL, nil)
		if err != nil {
			wsc.log("Failed to connect", "error", err)
		} else {
			wsc.mu.Lock()
			wsc.conn = conn
			wsc.ingestionID = uuid.New().String() // New ID for each connection
			wsc.mu.Unlock()

			wsc.onOpen()
			readErr := wsc.readMessages()
			var closeErr *websocket.CloseError
			if errors.As(readErr, &closeErr) {
				closeCode = closeErr.Code
			}

			// Connection closed, cleanup
			wsc.mu.Lock()
			wsc.conn = nil
			wsc.authorized = false
			if !wsc.authorizedAt.IsZero() && time.Since(wsc.authorizedAt) >= stableConnection {
				attempt = 0
			}
			wsc.authorizedAt = time.Time{}
			shouldReconnect := wsc.shouldReconnect
			wsc.mu.Unlock()

			if !shouldReconnect {
				wsc.log("Connection closed, not reconnecting")
				return
			}
		}

		delay := reconnectDelay(attempt, closeCode, rand.Float64)
		attempt++
		wsc.log("Reconnecting", "delay", delay, "closeCode", closeCode)
		select {
		case <-wsc.ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (wsc *WebSocketConnection) onOpen() {
	wsc.log("WebSocket connected. Sending init/auth message.")
	initMsg := NewInitMessage(wsc.token)
	wsc.sendRaw(initMsg)
}

func (wsc *WebSocketConnection) readMessages() error {
	wsc.mu.RLock()
	conn := wsc.conn
	wsc.mu.RUnlock()

	if conn == nil {
		return nil
	}

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			wsc.log("Error reading message", "error", err)
			return err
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

	if warning, ok := msg["warning"].(string); ok && warning != "" {
		wsc.log("Ingestion rejected part of a message", "warning", warning)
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
		wsc.authorizedAt = time.Now()
		wsc.mu.Unlock()

		wsc.log("Authorization acknowledged by server.")

		if wsc.onAuthorized != nil {
			wsc.onAuthorized(&ack)
		}

		// Replay in order: all process contexts first, then entities and interactions not acked
		// yet, then the rest, each oldest first. Contexts are replayed with fresh
		// seq/timestamp/ingestionID so they correctly identify the new connection session to the
		// backend.
		wsc.sendAllContextStarts()
		for _, data := range wsc.pendingObserved.snapshot() {
			wsc.sendBytes(data)
		}
		for _, data := range wsc.pending.snapshot() {
			wsc.sendBytes(data)
		}

	case "ack-observed":
		if hash, ok := msg["hash"].(string); ok {
			wsc.pendingObserved.ack(hashKey(hash))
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

	default:
		// Every other ack names a seq; contexts are not kept, so acking one finds nothing.
		if seq, ok := msg["seq"].(float64); ok {
			wsc.pending.ack(seqKey(int(seq)))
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

// sendRaw marshals a message and writes it to the WebSocket connection.
func (wsc *WebSocketConnection) sendRaw(message interface{}) {
	data, err := json.Marshal(message)
	if err != nil {
		wsc.log("Error marshaling message", "error", err)
		return
	}
	wsc.sendBytes(data)
}

// sendBytes writes an already marshaled message directly to the WebSocket connection.
// wMu ensures only one goroutine writes at a time (gorilla websocket requires
// a single concurrent writer).
func (wsc *WebSocketConnection) sendBytes(data []byte) {
	wsc.mu.RLock()
	conn := wsc.conn
	wsc.mu.RUnlock()

	if conn == nil {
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

	if msg, ok := message.(*contextStartRequest); ok {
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
		// Context messages are not kept until acked: replay regenerates them fresh from
		// processContexts.
		if authorized {
			wsc.sendRaw(contextMsg)
		}
		return
	}

	key := pendingKey(message)
	if key == "" {
		return
	}
	data, err := json.Marshal(message)
	if err != nil {
		wsc.log("Error marshaling message", "error", err)
		return
	}
	if isHashKey(key) {
		if dropped := wsc.pendingObserved.add(key, data); dropped > 0 {
			wsc.droppedObserved += dropped
			if isPowerOfTen(wsc.droppedObserved) {
				wsc.log("Dropped unacknowledged entity or interaction messages: too many were waiting",
					"droppedSoFar", wsc.droppedObserved, "maxMessages", maxPendingObserved, "maxBytes", maxPendingObservedBytes)
			}
		}
	} else if dropped := wsc.pending.add(key, data); dropped > 0 {
		wsc.droppedPending += dropped
		if isPowerOfTen(wsc.droppedPending) {
			wsc.log("Dropped unacknowledged messages: too many were waiting",
				"droppedSoFar", wsc.droppedPending, "maxMessages", maxPendingMessages, "maxBytes", maxPendingBytes)
		}
	}
	if authorized {
		wsc.sendBytes(data)
	}
}

// isPowerOfTen picks 1, 10, 100, ...: enough to notice drops, without a line per message during
// an outage.
func isPowerOfTen(n int) bool {
	l := math.Log10(float64(n))
	return l == math.Trunc(l)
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
