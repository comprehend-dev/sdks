package telemetry

import (
	"bytes"
	"log/slog"
	"os"
	"strconv"
	"strings"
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
	if getObservedEntity(wsc, "test-hash") == nil {
		t.Error("Expected message to be queued in unacknowledged")
	}
}

func TestPendingMessagesDropsTheOldestBeyondTheLimits(t *testing.T) {
	p := newPendingMessages(2, 1000)
	p.add("seq:1", []byte("one"))
	p.add("seq:2", []byte("two"))
	if dropped := p.add("seq:3", []byte("three")); dropped != 1 {
		t.Errorf("dropped %d, want 1", dropped)
	}
	p.ack("seq:2")
	if got := p.snapshot(); len(got) != 1 || string(got[0]) != "three" {
		t.Errorf("got %q", got)
	}

	p = newPendingMessages(100, 10)
	p.add("seq:1", []byte("12345"))
	p.add("seq:2", []byte("12345"))
	if dropped := p.add("seq:3", []byte("123")); dropped != 1 {
		t.Errorf("dropped %d, want 1", dropped)
	}
	// A message bigger than the whole limit is not kept at all.
	p.add("seq:4", []byte("12345678901"))
	if p.len() != 0 {
		t.Errorf("len %d, want 0", p.len())
	}
}

func TestReconnectDelay(t *testing.T) {
	one := func() float64 { return 1 }
	cases := []struct {
		attempt, code int
		want          time.Duration
	}{
		{0, 1006, time.Second},
		{3, 1011, 8 * time.Second},
		{10, 0, time.Minute},
		{1000, 1006, time.Minute},
		{0, 1008, time.Minute},
		{1, 1002, 2 * time.Minute},
		{3, 1008, 8 * time.Minute},
		{10, 1008, 10 * time.Minute},
	}
	for _, c := range cases {
		if got := reconnectDelay(c.attempt, c.code, one); got != c.want {
			t.Errorf("reconnectDelay(%d, %d) = %v, want %v", c.attempt, c.code, got, c.want)
		}
	}
	if got := reconnectDelay(0, 1006, func() float64 { return 0 }); got != 500*time.Millisecond {
		t.Errorf("half of the delay should be random, got %v", got)
	}
}

func TestQueueKeepsAtMostMaxPendingMessages(t *testing.T) {
	wsc := newWebSocketConnection("test-org", "test-token", WebSocketConnectionOptions{})
	for seq := 1; seq <= maxPendingMessages+3; seq++ {
		wsc.handleSendMessage(&CumulativeMetricsMessage{Event: "cumulative", Seq: seq})
	}
	queued := pendingWith[CumulativeMetricsMessage](wsc, "cumulative")
	if len(queued) != maxPendingMessages || queued[0].Seq != 4 {
		t.Errorf("got %d queued starting at %d", len(queued), queued[0].Seq)
	}
}

func TestEntitiesReplayFirstAndTelemetryDoesNotPushThemOut(t *testing.T) {
	wsc := newWebSocketConnection("test-org", "test-token", WebSocketConnectionOptions{})
	wsc.handleSendMessage(&CumulativeMetricsMessage{Event: "cumulative", Seq: 1})
	wsc.handleSendMessage(&NewObservedServiceMessage{Event: "new-entity", Type: "service", Hash: "svc", Name: "svc"})
	for seq := 2; seq <= maxPendingMessages*2; seq++ {
		wsc.handleSendMessage(&CumulativeMetricsMessage{Event: "cumulative", Seq: seq})
	}

	replay := allPending(wsc)
	if len(replay) != 1+maxPendingMessages {
		t.Fatalf("got %d queued messages", len(replay))
	}
	if !strings.Contains(string(replay[0]), `"hash":"svc"`) {
		t.Errorf("expected the entity to replay first, got %s", replay[0])
	}
}

func TestQueueKeepsAtMostMaxPendingObserved(t *testing.T) {
	wsc := newWebSocketConnection("test-org", "test-token", WebSocketConnectionOptions{})
	for i := 1; i <= maxPendingObserved+3; i++ {
		hash := "svc" + strconv.Itoa(i)
		wsc.handleSendMessage(&NewObservedServiceMessage{Event: "new-entity", Type: "service", Hash: hash, Name: "svc"})
	}
	queued := wsc.pendingObserved.snapshot()
	if len(queued) != maxPendingObserved || !strings.Contains(string(queued[0]), `"hash":"svc4"`) {
		t.Errorf("got %d queued starting with %s", len(queued), queued[0])
	}
}

func TestAckWithWarningIsLoggedAndDropsTheMessage(t *testing.T) {
	var logged bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	wsc := newWebSocketConnection("test-org", "test-token", WebSocketConnectionOptions{Logger: logger})
	wsc.handleSendMessage(&CumulativeMetricsMessage{Event: "cumulative", Seq: 7})

	wsc.onMessage([]byte(`{"type":"ack-cumulative","seq":7,"warning":"Rejected the message: data[0] is not a number"}`))

	if wsc.pending.len() != 0 {
		t.Error("expected the acked message to be dropped")
	}
	if !strings.Contains(logged.String(), "Rejected the message: data[0] is not a number") {
		t.Errorf("warning not logged: %s", logged.String())
	}
}

func TestInitNamesTheSDK(t *testing.T) {
	msg := NewInitMessage("token")
	if msg.SDK == nil || msg.SDK.Name != sdkModulePath || msg.SDK.Version == "" {
		t.Errorf("got %+v", msg.SDK)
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
