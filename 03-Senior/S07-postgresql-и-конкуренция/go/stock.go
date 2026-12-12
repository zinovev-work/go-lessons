package pgrace

import (
	"errors"
	"sync"
)

type Mode int

const (
	// ModeStale models SELECT qty -> UPDATE stock SET qty = observed - 1 (lost update).
	ModeStale Mode = iota
	// ModeConditional models UPDATE stock SET qty = qty - 1 WHERE sku = $1 AND qty > 0 RETURNING qty.
	ModeConditional
	// ModeLockedRead models SELECT qty FROM stock WHERE sku = $1 FOR UPDATE -> conditional UPDATE.
	ModeLockedRead
)

var ErrOutOfStock = errors.New("товар отсутствует на складе")

// StockEngine models concurrent row locking and MVCC vs stale read-then-write updates.
type StockEngine struct {
	rowLock  sync.Mutex
	mu       sync.Mutex
	stock    map[string]int
	receipts map[string][]string
}

func NewStockEngine(sku string, qty int) *StockEngine {
	return &StockEngine{
		stock:    map[string]int{sku: qty},
		receipts: make(map[string][]string),
	}
}

// ReadQty simulates an initial unlocked SELECT outside a row lock.
func (e *StockEngine) ReadQty(sku string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stock[sku]
}

// Reserve attempts to reserve 1 unit using the chosen concurrency strategy.
func (e *StockEngine) Reserve(sku, reqID string, mode Mode, observedBefore int, rollback bool) error {
	e.rowLock.Lock()
	defer e.rowLock.Unlock()

	e.mu.Lock()
	cur := e.stock[sku]
	e.mu.Unlock()

	var newQty int
	switch mode {
	case ModeStale:
		// Buggy pattern: ignores current row state after lock acquisition and uses stale observed value.
		if observedBefore < 1 {
			return ErrOutOfStock
		}
		newQty = observedBefore - 1
	case ModeConditional, ModeLockedRead:
		// PostgreSQL Read Committed re-evaluates WHERE qty > 0 against the latest committed tuple.
		if cur < 1 {
			return ErrOutOfStock
		}
		newQty = cur - 1
	}

	if rollback {
		return errors.New("transaction rolled back")
	}

	e.mu.Lock()
	e.stock[sku] = newQty
	e.receipts[sku] = append(e.receipts[sku], reqID)
	e.mu.Unlock()
	return nil
}

func (e *StockEngine) Snapshot(sku string) (qty int, receipts []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cp := make([]string, len(e.receipts[sku]))
	copy(cp, e.receipts[sku])
	return e.stock[sku], cp
}
