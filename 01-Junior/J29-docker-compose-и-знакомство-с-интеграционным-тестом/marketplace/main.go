package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type Product struct {
	SKU   string `json:"sku"`
	Price int64  `json:"price_kopecks"`
	Stock int64  `json:"stock"`
}

func main() {
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /products/{sku}", func(w http.ResponseWriter, r *http.Request) {
		var p Product
		err := db.QueryRowContext(r.Context(),
			"SELECT sku, price_kopecks, stock FROM products WHERE sku = $1",
			r.PathValue("sku")).Scan(&p.SKU, &p.Price, &p.Stock)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			log.Print(err)
			http.Error(w, "каталог временно недоступен", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(p); err != nil {
			log.Print(err)
		}
	})
	// J30: register the HTML catalog here.
	log.Fatal(http.ListenAndServe(":8080", mux))
}
