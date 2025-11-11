package telemetry

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	ingestionEndpoint = "wss://ingestion.comprehend.dev"
	reconnectDelay    = 1 * time.Second
)

// WebSocketConnection manages the WebSocket connection to the ingestion service
type WebSocketConnection struct {
	organization string
	token        string
	logger       *slog.Logger

	// Connection state
	mu               sync.RWMutex
	conn             *websocket.Conn
	authorized       bool
	shouldReconnect  bool
	ctx              context.Context
	cancel           context.CancelFunc
	reconnectTimer   *time.Timer

	// Message queues
	unacknowledgedObserved      map[string]interface{} // entity or interaction messages by hash
	unacknowledgedObservations  map[int]interface{}    // observation messages by seq
	messageChan                 chan interface{}       // Channel for sending messages
}

// NewWebSocketConnection creates a new WebSocket connection
func NewWebSocketConnection(organization, token string, logger *slog.Logger) *WebSocketConnection {
	ctx, cancel := context.WithCancel(context.Background())

	wsc := &WebSocketConnection{
		organization:               organization,
		token:                      token,
		logger:                     logger,
		shouldReconnect:            true,
		ctx:                        ctx,
		cancel:                     cancel,
		unacknowledgedObserved:     make(map[string]interface{}),
		unacknowledgedObservations: make(map[int]interface{}),
		messageChan:                make(chan interface{}, 100), // Buffered channel
	}

	// Start connection in a goroutine
	go wsc.connect()

	// Start message sender goroutine
	go wsc.messageSender()

	return wsc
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
		wsc.mu.Unlock()

		// Send init message
		wsc.onOpen()

		// Start reading messages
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
		wsc.mu.Lock()
		wsc.authorized = true
		wsc.mu.Unlock()

		wsc.log("Authorization acknowledged by server.")

		// Replay queued messages
		wsc.mu.RLock()
		observed := make([]interface{}, 0, len(wsc.unacknowledgedObserved))
		for _, msg := range wsc.unacknowledgedObserved {
			observed = append(observed, msg)
		}
		observations := make([]interface{}, 0, len(wsc.unacknowledgedObservations))
		for _, msg := range wsc.unacknowledgedObservations {
			observations = append(observations, msg)
		}
		wsc.mu.RUnlock()

		for _, msg := range observed {
			wsc.sendRaw(msg)
		}
		for _, msg := range observations {
			wsc.sendRaw(msg)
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
	}
}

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
	// Add to unacknowledged queues based on message type
	switch msg := message.(type) {
	case *NewObservedServiceMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
	case *NewObservedHttpRouteMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
	case *NewObservedDatabaseMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
	case *NewObservedHttpServiceMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
	case *NewObservedHttpRequestMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
	case *NewObservedDatabaseConnectionMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
	case *NewObservedDatabaseQueryMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObserved[msg.Hash] = msg
		wsc.mu.Unlock()
	case *ObservationMessage:
		wsc.mu.Lock()
		wsc.unacknowledgedObservations[msg.Seq] = msg
		wsc.mu.Unlock()
	}

	// Send if authorized
	wsc.mu.RLock()
	authorized := wsc.authorized
	wsc.mu.RUnlock()

	if authorized {
		wsc.sendRaw(message)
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
