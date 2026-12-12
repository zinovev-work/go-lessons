package kafkaconsumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// ErrPayloadConflict indicates that the same event_id arrived with different data.
var ErrPayloadConflict = errors.New("конфликт содержания события")

// Record mirrors a Kafka message delivered to a consumer group.
type Record struct {
	Topic     string
	Partition int32
	Offset    int64
	Key       string
	Value     []byte
}

// Event is the decoded business command from a topic message.
type Event struct {
	EventID string `json:"event_id"`
	Owner   string `json:"owner"`
	Delta   int64  `json:"delta"`
}

// ConsumerGroup abstracts the poll/commit lifecycle (maps to kgo.Client or kafka.Reader).
type ConsumerGroup interface {
	Poll(ctx context.Context) (Record, error)
	Commit(ctx context.Context, rec Record) error
}

// LedgerStore persists inbox entries and balance updates atomically.
type LedgerStore struct {
	mu       sync.Mutex
	inbox    map[string]Event
	balances map[string]int64
}

// NewLedgerStore initializes balances per owner (matching M26: owner "7" starts with 5).
func NewLedgerStore(initial map[string]int64) *LedgerStore {
	b := make(map[string]int64, len(initial))
	for k, v := range initial {
		b[k] = v
	}
	return &LedgerStore{
		inbox:    make(map[string]Event),
		balances: b,
	}
}

// ApplyOnce executes inbox deduplication + balance update atomically.
// Returns applied=true on first application, applied=false on idempotent duplicate.
func (s *LedgerStore) ApplyOnce(ev Event) (applied bool, balance int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if prev, seen := s.inbox[ev.EventID]; seen {
		if prev.Owner != ev.Owner || prev.Delta != ev.Delta {
			return false, 0, fmt.Errorf("%s: %w", ev.EventID, ErrPayloadConflict)
		}
		return false, s.balances[ev.Owner], nil
	}
	cur := s.balances[ev.Owner]
	if cur+ev.Delta < 0 {
		return false, cur, fmt.Errorf("недостаточный остаток для %s", ev.Owner)
	}
	s.inbox[ev.EventID] = ev
	s.balances[ev.Owner] = cur + ev.Delta
	return true, s.balances[ev.Owner], nil
}

// Snapshot returns current balance and inbox size for verification.
func (s *LedgerStore) Snapshot(owner string) (balance int64, inboxCount int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.balances[owner], len(s.inbox)
}

// ProcessOnce polls one message, applies it to the store, and commits offset ONLY after ApplyOnce succeeds.
// If stopAfterCommit is true, it returns before Commit to simulate a crash between DB commit and offset commit.
func ProcessOnce(ctx context.Context, cg ConsumerGroup, store *LedgerStore, stopAfterCommit bool) (Record, bool, int64, error) {
	rec, err := cg.Poll(ctx)
	if err != nil {
		return Record{}, false, 0, err
	}
	var ev Event
	if err := json.Unmarshal(rec.Value, &ev); err != nil {
		return rec, false, 0, fmt.Errorf("offset %d: %w", rec.Offset, err)
	}
	applied, bal, err := store.ApplyOnce(ev)
	if err != nil {
		return rec, false, 0, err
	}
	if stopAfterCommit {
		return rec, applied, bal, errors.New("сбой после commit БД")
	}
	if err := cg.Commit(ctx, rec); err != nil {
		return rec, applied, bal, err
	}
	return rec, applied, bal, nil
}
