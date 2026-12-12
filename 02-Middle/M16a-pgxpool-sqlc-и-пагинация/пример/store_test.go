package pgxstore

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestPoolConfigAndPGErrorClassification(t *testing.T) {
	cfg, err := BuildPoolConfig("postgres://shop:secret@127.0.0.1:5432/shop?sslmode=disable", 16, 2)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConns != 16 || cfg.MinConns != 2 {
		t.Fatalf("unexpected pool bounds: max=%d min=%d", cfg.MaxConns, cfg.MinConns)
	}

	dupErr := ClassifyPGError(fmt.Errorf("insert: %w", &pgconn.PgError{
		Code:           "23505",
		ConstraintName: "orders_pkey",
	}))
	if !errors.Is(dupErr, ErrDuplicate) {
		t.Fatalf("expected ErrDuplicate, got %v", dupErr)
	}

	deadlockErr := ClassifyPGError(&pgconn.PgError{Code: "40P01"})
	if !errors.Is(deadlockErr, ErrRetryable) {
		t.Fatalf("expected ErrRetryable, got %v", deadlockErr)
	}
}

func TestKeysetStableUnderConcurrentInsertsAndBatch(t *testing.T) {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	// Sorted newest -> oldest: IDs 5, 4, 3, 2, 1 (3 and 4 share timestamp to verify tie-breaker ID).
	rows := []OrderRow{
		{ID: 5, SKU: "E", PriceKopecks: 500, CreatedAt: base.Add(4 * time.Second)},
		{ID: 4, SKU: "D", PriceKopecks: 400, CreatedAt: base.Add(3 * time.Second)},
		{ID: 3, SKU: "C", PriceKopecks: 300, CreatedAt: base.Add(3 * time.Second)},
		{ID: 2, SKU: "B", PriceKopecks: 200, CreatedAt: base.Add(2 * time.Second)},
		{ID: 1, SKU: "A", PriceKopecks: 100, CreatedAt: base.Add(1 * time.Second)},
	}

	batch := BuildInsertBatch(rows)
	if batch.Len() != 5 {
		t.Fatalf("expected batch len 5, got %d", batch.Len())
	}

	page1, next1 := KeysetPage(rows, nil, 2)
	if len(page1) != 2 || page1[0].ID != 5 || page1[1].ID != 4 || next1 == "" {
		t.Fatalf("unexpected page1: %+v next=%q", page1, next1)
	}

	// Simulate a brand new row ID=6 arriving before the client asks for page 2.
	rowsWithInsert := append([]OrderRow{{ID: 6, SKU: "F", PriceKopecks: 600, CreatedAt: base.Add(5 * time.Second)}}, rows...)

	cur1, err := DecodeCursor(next1)
	if err != nil {
		t.Fatal(err)
	}
	page2, next2 := KeysetPage(rowsWithInsert, &cur1, 2)
	// Keyset skips ID=4 & older? Wait: page1 returned 5 and 4, so page2 MUST start at ID=3 (NOT duplicate ID=4 like OFFSET 2 would!).
	if len(page2) != 2 || page2[0].ID != 3 || page2[1].ID != 2 || next2 == "" {
		t.Fatalf("unexpected page2 after concurrent insert: %+v", page2)
	}

	if _, err := DecodeCursor("bad%%%"); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("expected ErrBadCursor, got %v", err)
	}
	t.Logf("verified: page1=[%d,%d] page2=[%d,%d] batch=%d",
		page1[0].ID, page1[1].ID, page2[0].ID, page2[1].ID, batch.Len())
}
