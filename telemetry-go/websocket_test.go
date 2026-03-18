package telemetry

import (
	"log/slog"
	"os"
	"testing"
	"time"
)

func TestWebSocketConnectionCreation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelError,
	}))

	wsc := NewWebSocketConnection("test-org", "test-token", WebSocketConnectionOptions{
		Logger: logger,
	})
	if wsc == nil {
		t.Fatal("Expected non-nil WebSocketConnection")
	}

	// Give it a moment to attempt connection
	time.Sleep(100 * time.Millisecond)

	err := wsc.Close()
	if err != nil {
		t.Logf("Close returned error (expected if not connected): %v", err)
	}
}

func TestWebSocketConnectionSendMessage(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelError,
	}))

	wsc := NewWebSocketConnection("test-org", "test-token", WebSocketConnectionOptions{
		Logger: logger,
	})
	defer wsc.Close()

	serviceMsg := &NewObservedServiceMessage{
		Event: "new-entity",
		Type:  "service",
		Hash:  "test-hash",
		Name:  "test-service",
	}

	// This should queue the message without error
	wsc.SendMessage(serviceMsg)

	// Give it a moment to process
	time.Sleep(100 * time.Millisecond)

	// Verify it was queued (not yet acknowledged since we're not connected)
	wsc.mu.RLock()
	_, queued := wsc.unacknowledgedObserved["test-hash"]
	wsc.mu.RUnlock()

	if !queued {
		t.Error("Expected message to be queued in unacknowledged")
	}
}

func TestInitMessageCreation(t *testing.T) {
	msg := NewInitMessage("test-token-123")

	if msg.Event != "init" {
		t.Errorf("Expected event 'init', got %s", msg.Event)
	}
	if msg.ProtocolVersion != 2 {
		t.Errorf("Expected protocol version 2, got %d", msg.ProtocolVersion)
	}
	if msg.Token != "test-token-123" {
		t.Errorf("Expected token 'test-token-123', got %s", msg.Token)
	}
}

func TestNextSeq(t *testing.T) {
	wsc := NewWebSocketConnection("test-org", "test-token", WebSocketConnectionOptions{})
	defer wsc.Close()

	seq1 := wsc.NextSeq()
	seq2 := wsc.NextSeq()
	seq3 := wsc.NextSeq()

	if seq1 >= seq2 || seq2 >= seq3 {
		t.Errorf("Expected strictly increasing seq numbers, got %d, %d, %d", seq1, seq2, seq3)
	}
}
