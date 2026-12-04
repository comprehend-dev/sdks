package telemetry

import (
	"container/list"
	"strconv"
	"strings"
	"sync"
)

// pendingMessages holds messages sent but not yet acknowledged, to send again after a reconnect,
// oldest first.
//
// Bounded by count and by size: while ingestion is unreachable the host keeps producing
// telemetry, and holding all of it would grow the application's memory without limit. Losing the
// oldest telemetry is the lesser harm.
type pendingMessages struct {
	mu          sync.Mutex
	maxMessages int
	maxBytes    int
	order       *list.List // of *pendingEntry, oldest first
	byKey       map[string]*list.Element
	bytes       int
}

type pendingEntry struct {
	key  string
	data []byte // the message as sent, marshaled once
}

func newPendingMessages(maxMessages, maxBytes int) *pendingMessages {
	return &pendingMessages{
		maxMessages: maxMessages,
		maxBytes:    maxBytes,
		order:       list.New(),
		byKey:       make(map[string]*list.Element),
	}
}

// add stores a message and returns how many of the oldest ones were dropped to make room.
func (p *pendingMessages) add(key string, data []byte) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.remove(key)
	p.byKey[key] = p.order.PushBack(&pendingEntry{key: key, data: data})
	p.bytes += len(data)
	dropped := 0
	for p.order.Len() > p.maxMessages || p.bytes > p.maxBytes {
		p.remove(p.order.Front().Value.(*pendingEntry).key)
		dropped++
	}
	return dropped
}

func (p *pendingMessages) ack(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.remove(key)
}

// snapshot returns the messages, oldest first.
func (p *pendingMessages) snapshot() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	result := make([][]byte, 0, p.order.Len())
	for e := p.order.Front(); e != nil; e = e.Next() {
		result = append(result, e.Value.(*pendingEntry).data)
	}
	return result
}

func (p *pendingMessages) len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.order.Len()
}

func (p *pendingMessages) remove(key string) {
	if e, ok := p.byKey[key]; ok {
		p.bytes -= len(e.Value.(*pendingEntry).data)
		p.order.Remove(e)
		delete(p.byKey, key)
	}
}

func hashKey(hash string) string { return "hash:" + hash }
func seqKey(seq int) string      { return "seq:" + strconv.Itoa(seq) }

// isHashKey tells an entity or interaction message from the rest.
func isHashKey(key string) bool { return strings.HasPrefix(key, "hash:") }

// pendingKey is the key a message is acknowledged under, or "" for one that is not kept.
func pendingKey(message interface{}) string {
	switch m := message.(type) {
	case *NewObservedServiceMessage:
		return hashKey(m.Hash)
	case *NewObservedHttpRouteMessage:
		return hashKey(m.Hash)
	case *NewObservedDatabaseMessage:
		return hashKey(m.Hash)
	case *NewObservedHttpServiceMessage:
		return hashKey(m.Hash)
	case *NewObservedHttpRequestMessage:
		return hashKey(m.Hash)
	case *NewObservedDatabaseConnectionMessage:
		return hashKey(m.Hash)
	case *ObservationMessage:
		return seqKey(m.Seq)
	case *TraceSpansMessage:
		return seqKey(m.Seq)
	case *DatabaseQueryMessage:
		return seqKey(m.Seq)
	case *TimeSeriesMetricsMessage:
		return seqKey(m.Seq)
	case *CumulativeMetricsMessage:
		return seqKey(m.Seq)
	}
	return ""
}
