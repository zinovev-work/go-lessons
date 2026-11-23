package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"
)

func TestReserveRollback(t *testing.T) {
	dsn := os.Getenv("SHOP_TEST_DSN")
	if dsn == "" {
		t.Skip("требуется SHOP_TEST_DSN с учебной базой")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var sku string
	err = db.QueryRowContext(ctx,
		"INSERT INTO products VALUES (gen_random_uuid()::text, 125, 10) RETURNING sku").Scan(&sku)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec("DELETE FROM products WHERE sku = $1", sku); err != nil {
			t.Error(err)
		}
	}()
	err = reserve(ctx, db, []Line{{SKU: sku, Qty: 2}, {SKU: sku + "-missing", Qty: 1}})
	if !errors.Is(err, errUnavailable) {
		t.Fatalf("ожидали отказ склада, получили %v", err)
	}
	var stock int
	if err := db.QueryRowContext(ctx, "SELECT stock FROM products WHERE sku=$1", sku).Scan(&stock); err != nil {
		t.Fatal(err)
	}
	if stock != 10 {
		t.Fatalf("после отката осталось %d из 10", stock)
	}
	if err := reserve(ctx, db, []Line{{SKU: sku, Qty: 3}}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT stock FROM products WHERE sku=$1", sku).Scan(&stock); err != nil {
		t.Fatal(err)
	}
	if stock != 7 {
		t.Fatalf("после резерва осталось %d, ожидаем 7", stock)
	}
}
