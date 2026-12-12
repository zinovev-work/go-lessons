package pgrace

import (
	"errors"
	"sync"
	"testing"
)

func TestConcurrentStockModes(t *testing.T) {
	// 1. Stale read-then-write reproduces lost update: two receipts sold for qty=1.
	stale := NewStockEngine("A", 1)
	obsA := stale.ReadQty("A")
	obsB := stale.ReadQty("A")
	var wg sync.WaitGroup
	for _, id := range []string{"r1", "r2"} {
		obs := obsA
		if id == "r2" {
			obs = obsB
		}
		wg.Go(func() {
			_ = stale.Reserve("A", id, ModeStale, obs, false)
		})
	}
	wg.Wait()
	qty, recs := stale.Snapshot("A")
	if qty != 0 || len(recs) != 2 {
		t.Fatalf("expected stale bug to oversell 2 receipts at qty=0, got qty=%d recs=%v", qty, recs)
	}

	// 2. Conditional UPDATE & FOR UPDATE allow only 1 winner out of 2 concurrent buyers.
	for _, mode := range []Mode{ModeConditional, ModeLockedRead} {
		eng := NewStockEngine("A", 1)
		var g sync.WaitGroup
		var mu sync.Mutex
		wins, misses := 0, 0
		for _, id := range []string{"r1", "r2"} {
			g.Go(func() {
				err := eng.Reserve("A", id, mode, 1, false)
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					wins++
				} else if errors.Is(err, ErrOutOfStock) {
					misses++
				}
			})
		}
		g.Wait()
		q, r := eng.Snapshot("A")
		if q != 0 || wins != 1 || misses != 1 || len(r) != 1 {
			t.Fatalf("mode %v failed invariant: qty=%d wins=%d misses=%d recs=%v", mode, q, wins, misses, r)
		}
	}

	// 3. Rollback of r1 lets r2 win cleanly.
	rb := NewStockEngine("A", 1)
	_ = rb.Reserve("A", "r1", ModeConditional, 1, true)
	if err := rb.Reserve("A", "r2", ModeConditional, 1, false); err != nil {
		t.Fatalf("r2 should win after r1 rollback: %v", err)
	}
	q, r := rb.Snapshot("A")
	if q != 0 || len(r) != 1 || r[0] != "r2" {
		t.Fatalf("expected r2 winner after rollback, got qty=%d recs=%v", q, r)
	}
	t.Logf("verified: stale_oversell=2 conditional=1_winner rollback_handoff=%v", r)
}
