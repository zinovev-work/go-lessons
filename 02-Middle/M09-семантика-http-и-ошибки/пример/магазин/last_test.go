package main

import (
	"database/sql"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestLastUnit(t *testing.T) {
	dsn := os.Getenv("SHOP_TEST_DSN")
	if dsn == "" {
		t.Skip("нужна учебная база")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		"CREATE TEMP TABLE products (sku text PRIMARY KEY, stock bigint)",
		"CREATE TEMP TABLE api_orders (id bigint GENERATED ALWAYS AS IDENTITY, sku text, quantity bigint)",
		"INSERT INTO products VALUES ('A',1)",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	h := orders(db)
	for _, want := range []int{201, 409} {
		r := httptest.NewRequest("POST", "/orders", strings.NewReader(`{"sku":"A","quantity":1}`))
		r.Header.Set("Authorization", "Bearer demo")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		res := w.Result()
		res.Body.Close()
		t.Log(res.StatusCode, res.Header.Get("Content-Type"), strings.TrimSpace(w.Body.String()))
		if res.StatusCode != want || res.Header.Get("Content-Type") != "application/json" {
			t.Fail()
		}
		if want == 201 && (res.Header.Get("Location") != "/orders/1" || strings.TrimSpace(w.Body.String()) != `{"order_id":1}`) {
			t.Fail()
		}
		if want == 409 && strings.TrimSpace(w.Body.String()) != `{"code":"unavailable"}` {
			t.Fail()
		}
	}

	var count, units, left int
	err = db.QueryRow(`SELECT count(*),coalesce(sum(quantity),0),
    (SELECT stock FROM products WHERE sku='A') FROM api_orders`).Scan(&count, &units, &left)
	if err != nil || count != 1 || units != 1 || left != 0 {
		t.Fatal(count, units, left, err)
	}
	t.Log(count, units, left)
}
