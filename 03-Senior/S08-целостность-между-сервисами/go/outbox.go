package outboxinbox

import (
	"errors"
	"fmt"
	"sync"
)

// Event represents an order domain event stored alongside the business row.
type Event struct {
	ID      string
	OrderID string
	Owner   string
	Delta   int64
	Sent    bool
	Claimed bool
}

// SourceDB models the producer's transactional orders + outbox tables.
type SourceDB struct {
	mu     sync.Mutex
	orders map[string]int64
	outbox []*Event
}

// NewSourceDB creates a producer store.
func NewSourceDB() *SourceDB {
	return &SourceDB{orders: make(map[string]int64)}
}

// CreateOrderTx writes both the business order and its outbox row in one critical section.
func (db *SourceDB) CreateOrderTx(ev Event) {
	db.mu.Lock()
	defer db.mu.Unlock()
	db.orders[ev.OrderID] = ev.Delta
	cp := ev
	cp.Sent = false
	cp.Claimed = false
	db.outbox = append(db.outbox, &cp)
}

// ClaimUnsent models `SELECT ... FOR UPDATE SKIP LOCKED` for parallel relay workers.
func (db *SourceDB) ClaimUnsent(limit int) []Event {
	db.mu.Lock()
	defer db.mu.Unlock()
	var batch []Event
	for _, ev := range db.outbox {
		if ev.Sent || ev.Claimed {
			continue
		}
		ev.Claimed = true
		batch = append(batch, *ev)
		if len(batch) == limit {
			break
		}
	}
	return batch
}

// MarkSent confirms delivery in outbox; ReleaseClaim returns an item on crash/failure.
func (db *SourceDB) MarkSent(id string) {
	db.mu.Lock()
	defer db.mu.Unlock()
	for _, ev := range db.outbox {
		if ev.ID == id {
			ev.Sent = true
			ev.Claimed = false
		}
	}
}

func (db *SourceDB) ReleaseClaim(id string) {
	db.mu.Lock()
	defer db.mu.Unlock()
	for _, ev := range db.outbox {
		if ev.ID == id {
			ev.Claimed = false
		}
	}
}

// Broker simulates an at-least-once log where retries after crash produce duplicate offsets.
type Broker struct {
	mu  sync.Mutex
	log []Event
}

func (b *Broker) Publish(ev Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.log = append(b.log, ev)
}

func (b *Broker) Snapshot() []Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Event, len(b.log))
	copy(out, b.log)
	return out
}

// SinkDB models the consumer's inbox + balance tables.
type SinkDB struct {
	mu       sync.Mutex
	inbox    map[string]Event
	balances map[string]int64
}

func NewSinkDB(initial map[string]int64) *SinkDB {
	b := make(map[string]int64, len(initial))
	for k, v := range initial {
		b[k] = v
	}
	return &SinkDB{inbox: make(map[string]Event), balances: b}
}

// ApplyTx inserts into inbox ON CONFLICT DO NOTHING and updates balance only if inserted.
func (s *SinkDB) ApplyTx(ev Event) (applied bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.inbox[ev.ID]; ok {
		if prev.Owner != ev.Owner || prev.Delta != ev.Delta {
			return false, fmt.Errorf("конфликт события %s", ev.ID)
		}
		return false, nil
	}
	s.inbox[ev.ID] = ev
	s.balances[ev.Owner] += ev.Delta
	return true, nil
}

func (s *SinkDB) Balance(owner string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.balances[owner]
}

// RelayOnce publishes claimed outbox entries; if crashBeforeMark is true, it fails after Publish.
func RelayOnce(src *SourceDB, broker *Broker, crashBeforeMark bool) error {
	batch := src.ClaimUnsent(10)
	for _, ev := range batch {
		broker.Publish(ev)
		if crashBeforeMark {
			src.ReleaseClaim(ev.ID)
			return errors.New("сбой ретранслятора до отметки sent=true")
		}
		src.MarkSent(ev.ID)
	}
	return nil
}
