package kafkaconsumer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"
)

type memBroker struct {
	mu        sync.Mutex
	records   []Record
	nextFetch int
	committed int64
}

func newMemBroker(events ...Event) *memBroker {
	recs := make([]Record, 0, len(events))
	for i, ev := range events {
		raw, _ := json.Marshal(ev)
		recs = append(recs, Record{
			Topic:     "shop.events",
			Partition: 0,
			Offset:    int64(i),
			Key:       ev.Owner,
			Value:     raw,
		})
	}
	return &memBroker{records: recs, committed: 0}
}

func (b *memBroker) restartGroup() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextFetch = int(b.committed)
}

func (b *memBroker) Poll(ctx context.Context) (Record, error) {
	if err := ctx.Err(); err != nil {
		return Record{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.nextFetch >= len(b.records) {
		return Record{}, io.EOF
	}
	rec := b.records[b.nextFetch]
	b.nextFetch++
	return rec, nil
}

func (b *memBroker) Commit(ctx context.Context, rec Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.committed = rec.Offset + 1
	return nil
}

func TestConsumerCrashDuplicateAndConflict(t *testing.T) {
	broker := newMemBroker(
		Event{EventID: "e7", Owner: "7", Delta: -2},
		Event{EventID: "e7", Owner: "7", Delta: -2},
		Event{EventID: "e7", Owner: "7", Delta: -3},
	)
	store := NewLedgerStore(map[string]int64{"7": 5})
	ctx := context.Background()

	// 1. Offset 0: DB commit succeeds, crash before Kafka offset commit.
	rec0, applied0, bal0, err := ProcessOnce(ctx, broker, store, true)
	if err == nil || rec0.Offset != 0 || !applied0 || bal0 != 3 {
		t.Fatalf("unexpected crash step: rec=%+v applied=%v bal=%d err=%v", rec0, applied0, bal0, err)
	}
	if broker.committed != 0 {
		t.Fatalf("expected committed=0 before Commit, got %d", broker.committed)
	}

	// 2. Restart group from committed=0: re-reads offset 0, deduplicates, commits offset=1.
	broker.restartGroup()
	recReplay, appliedReplay, balReplay, err := ProcessOnce(ctx, broker, store, false)
	if err != nil || recReplay.Offset != 0 || appliedReplay || balReplay != 3 {
		t.Fatalf("unexpected replay: rec=%+v applied=%v bal=%d err=%v", recReplay, appliedReplay, balReplay, err)
	}

	// 3. Offset 1: producer sent a duplicate with same event_id=e7, deduplicated, commits offset=2.
	recDup, appliedDup, balDup, err := ProcessOnce(ctx, broker, store, false)
	if err != nil || recDup.Offset != 1 || appliedDup || balDup != 3 || broker.committed != 2 {
		t.Fatalf("unexpected duplicate step: rec=%+v applied=%v bal=%d committed=%d err=%v",
			recDup, appliedDup, balDup, broker.committed, err)
	}

	// 4. Offset 2: same event_id=e7 with conflicting delta=-3 stops without advancing offset.
	_, _, _, err = ProcessOnce(ctx, broker, store, false)
	if !errors.Is(err, ErrPayloadConflict) {
		t.Fatalf("expected ErrPayloadConflict, got %v", err)
	}
	if broker.committed != 2 {
		t.Fatalf("committed offset must stay 2 on conflict, got %d", broker.committed)
	}

	// 5. Context cancellation stops cleanly before Poll.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, _, err := ProcessOnce(canceled, broker, store, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	bal, count := store.Snapshot("7")
	if bal != 3 || count != 1 {
		t.Fatalf("expected balance=3 inbox=1, got balance=%d inbox=%d", bal, count)
	}
	t.Logf("verified: replay=ok dup=ok conflict_stopped_at=%d balance=%d inbox=%d", broker.committed, bal, count)
}
