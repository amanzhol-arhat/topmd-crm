package adapters

import (
	"context"
	"sync"
	"time"
)

// EventDedupStore deduplicates incoming external webhook events by key with a TTL
// (Valkey SET <key> 1 NX EX 300 in production, in-memory in fixtures/tests).
type EventDedupStore interface {
	// AcquireEvent returns true if the event key was newly recorded, or false if it was already seen.
	AcquireEvent(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// RealtimeBroker publishes and subscribes to tenant-scoped event channels (org:<organization_id>:events).
type RealtimeBroker interface {
	Publish(ctx context.Context, channel string, payload []byte) error
	Subscribe(ctx context.Context, channel string) (<-chan []byte, func(), error)
}

// MemoryDedupStore is an in-memory EventDedupStore for fixtures/fallback and unit tests.
type MemoryDedupStore struct {
	mu      sync.Mutex
	entries map[string]time.Time
	now     func() time.Time
}

// NewMemoryDedupStore creates an in-memory webhook deduplication store.
func NewMemoryDedupStore() *MemoryDedupStore {
	return &MemoryDedupStore{
		entries: make(map[string]time.Time),
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// AcquireEvent implements EventDedupStore with TTL expiration.
func (m *MemoryDedupStore) AcquireEvent(_ context.Context, key string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		ttl = 300 * time.Second
	}
	now := m.now()

	m.mu.Lock()
	defer m.mu.Unlock()

	for k, exp := range m.entries {
		if !now.Before(exp) {
			delete(m.entries, k)
		}
	}
	if exp, ok := m.entries[key]; ok && now.Before(exp) {
		return false, nil
	}
	m.entries[key] = now.Add(ttl)
	return true, nil
}

// MemoryRealtimeBroker is an in-memory Pub/Sub RealtimeBroker for fixtures/fallback and unit tests.
type MemoryRealtimeBroker struct {
	mu     sync.RWMutex
	nextID uint64
	subs   map[string]map[uint64]chan []byte
}

// NewMemoryRealtimeBroker creates an in-memory RealtimeBroker.
func NewMemoryRealtimeBroker() *MemoryRealtimeBroker {
	return &MemoryRealtimeBroker{
		subs: make(map[string]map[uint64]chan []byte),
	}
}

// Publish fans out payload to all active subscribers of channel without blocking.
func (b *MemoryRealtimeBroker) Publish(_ context.Context, channel string, payload []byte) error {
	b.mu.RLock()
	defer b.mu.RUnlock()

	channelSubs := b.subs[channel]
	for _, ch := range channelSubs {
		msg := append([]byte(nil), payload...)
		select {
		case ch <- msg:
		default:
			// Drop if slow consumer buffer is full to avoid stalling publishers.
		}
	}
	return nil
}

// Subscribe registers a listener on channel and returns a receive-only channel plus unsubscribe callback.
func (b *MemoryRealtimeBroker) Subscribe(_ context.Context, channel string) (<-chan []byte, func(), error) {
	ch := make(chan []byte, 64)

	b.mu.Lock()
	b.nextID++
	id := b.nextID
	if b.subs[channel] == nil {
		b.subs[channel] = make(map[uint64]chan []byte)
	}
	b.subs[channel][id] = ch
	b.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			if m, ok := b.subs[channel]; ok {
				if c, exists := m[id]; exists {
					delete(m, id)
					close(c)
				}
				if len(m) == 0 {
					delete(b.subs, channel)
				}
			}
			b.mu.Unlock()
		})
	}
	return ch, unsub, nil
}
