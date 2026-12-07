package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
)

type orderInput struct {
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print(err)
	}
}

func problem(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]string{"code": code})
}

func insertOrder(ctx context.Context, db *sql.DB, in orderInput) (int64, error) {
	const query = `WITH reserved AS (
		UPDATE products SET stock = stock - $2
		WHERE sku = $1 AND stock >= $2 RETURNING sku
	)
	INSERT INTO api_orders(sku, quantity)
	SELECT sku, $2 FROM reserved RETURNING id`
	var id int64
	err := db.QueryRowContext(ctx, query, in.SKU, in.Quantity).Scan(&id)
	return id, err
}

func orders(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in orderInput
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if err != nil || json.Unmarshal(body, &in) != nil {
			problem(w, 400, "invalid_json")
			return
		}
		if in.SKU == "" || in.Quantity < 1 {
			problem(w, 422, "invalid_order")
			return
		}
		id, err := insertOrder(r.Context(), db, in)
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 409, "unavailable")
			return
		}
		if err != nil {
			log.Print(err)
			problem(w, 503, "storage")
			return
		}
		w.Header().Set("Location", fmt.Sprintf("/orders/%d", id))
		reply(w, 201, map[string]int64{"order_id": id})
	}
}
