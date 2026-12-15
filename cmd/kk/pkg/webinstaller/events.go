package webinstaller

import (
	"encoding/json"
	"sync"
)

type streamEvent struct {
	ID   uint64
	Type string
	Data json.RawMessage
}
type eventBuffer struct {
	mu       sync.Mutex
	next     uint64
	evicted  uint64
	records  []streamEvent
	capacity int
	notify   chan struct{}
}

func newEventBuffer(capacity int) *eventBuffer {
	return &eventBuffer{capacity: capacity, notify: make(chan struct{})}
}
func (b *eventBuffer) reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next = 0
	b.evicted = 0
	b.records = nil
	close(b.notify)
	b.notify = make(chan struct{})
}
func (b *eventBuffer) nextID(min uint64) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if min > b.next {
		b.next = min
	}
	b.next++
	return b.next
}

// idleID reserves a unicast heartbeat only when no shared events await delivery.
func (b *eventBuffer) idleID(last uint64) (uint64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.records) > 0 && b.records[len(b.records)-1].ID > last {
		return 0, false
	}
	if last > b.next {
		b.next = last
	}
	b.next++
	return b.next, true
}
func (b *eventBuffer) publish(kind string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next++
	b.records = append(b.records, streamEvent{ID: b.next, Type: kind, Data: raw})
	if len(b.records) > b.capacity {
		b.evicted = b.records[len(b.records)-b.capacity-1].ID
		b.records = append([]streamEvent(nil), b.records[len(b.records)-b.capacity:]...)
	}
	close(b.notify)
	b.notify = make(chan struct{})
}
func (b *eventBuffer) since(id uint64) ([]streamEvent, <-chan struct{}, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	stale := id > b.next || id < b.evicted
	var out []streamEvent
	for _, event := range b.records {
		if event.ID > id {
			out = append(out, event)
		}
	}
	return out, b.notify, stale
}
