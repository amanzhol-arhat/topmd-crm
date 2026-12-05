package adapters

import (
	"context"
	"testing"
	"time"
)

func TestMemoryDedupStore_AcquireAndExpire(t *testing.T) {
	store := NewMemoryDedupStore()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }

	ok, err := store.AcquireEvent(context.Background(), "webhook:omnichannel:evt-1", 300*time.Second)
	if err != nil || !ok {
		t.Fatalf("first acquire = (%v, %v), want (true, nil)", ok, err)
	}

	ok, err = store.AcquireEvent(context.Background(), "webhook:omnichannel:evt-1", 300*time.Second)
	if err != nil || ok {
		t.Fatalf("duplicate acquire = (%v, %v), want (false, nil)", ok, err)
	}

	// Advance past TTL: key expires and can be acquired again.
	now = now.Add(301 * time.Second)
	ok, err = store.AcquireEvent(context.Background(), "webhook:omnichannel:evt-1", 300*time.Second)
	if err != nil || !ok {
		t.Fatalf("post-TTL acquire = (%v, %v), want (true, nil)", ok, err)
	}
}

func TestMemoryRealtimeBroker_ChannelIsolation(t *testing.T) {
	broker := NewMemoryRealtimeBroker()
	ctx := context.Background()

	chRakhat, unsubRakhat, err := broker.Subscribe(ctx, "org:rakhat:events")
	if err != nil {
		t.Fatalf("subscribe rakhat: %v", err)
	}
	defer unsubRakhat()

	chNDDA, unsubNDDA, err := broker.Subscribe(ctx, "org:ndda:events")
	if err != nil {
		t.Fatalf("subscribe ndda: %v", err)
	}
	defer unsubNDDA()

	if err := broker.Publish(ctx, "org:ndda:events", []byte(`{"org":"ndda"}`)); err != nil {
		t.Fatalf("publish ndda: %v", err)
	}
	if err := broker.Publish(ctx, "org:rakhat:events", []byte(`{"org":"rakhat"}`)); err != nil {
		t.Fatalf("publish rakhat: %v", err)
	}

	gotNDDA := string(<-chNDDA)
	if gotNDDA != `{"org":"ndda"}` {
		t.Fatalf("ndda got %q, want ndda payload", gotNDDA)
	}
	gotRakhat := string(<-chRakhat)
	if gotRakhat != `{"org":"rakhat"}` {
		t.Fatalf("rakhat got %q, want rakhat payload", gotRakhat)
	}
}
