package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"strconv"

	"example.com/marketplace/tabular"
)

var catalog = template.Must(template.New("catalog").Parse(`<!DOCTYPE html>
<html lang="ru"><meta charset="utf-8"><title>Каталог</title><h1>Каталог</h1>
<table><tr><th>Артикул</th><th>Цена, коп.</th><th>Остаток</th></tr>
{{range .Products}}
<tr><td>{{.SKU}}</td><td>{{.Price}}</td><td>{{.Stock}}</td></tr>
{{end}}</table>
{{if .Message}}<p>{{.Message}}</p>{{end}}
<form method="post" action="/imports" enctype="multipart/form-data">
<label>Прайс-лист CSV <input type="file" name="prices" required></label>
<button>Обновить цены</button></form></html>`))

type priceRow struct {
	sku   string
	price int64
}

func readPrices(src io.Reader) ([]priceRow, error) {
	records, err := tabular.Read(src, []string{"sku", "price_kopecks"})
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, errors.New("после заголовка нужна хотя бы одна цена")
	}
	var updates []priceRow
	for i, record := range records {
		price, err := strconv.ParseInt(record[1], 10, 64)
		if err != nil || price < 0 || record[0] == "" {
			return nil, fmt.Errorf("запись %d: нужны артикул и целая неотрицательная цена", i+2)
		}
		updates = append(updates, priceRow{record[0], price})
	}
	return updates, nil
}

func writePrices(ctx context.Context, db *sql.DB, updates []priceRow) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, row := range updates {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO products (sku,price_kopecks,stock) VALUES ($1,$2,0) ON CONFLICT (sku) DO UPDATE SET price_kopecks=EXCLUDED.price_kopecks",
			row.sku, row.price)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func catalogError(w http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(w, "каталог временно недоступен", http.StatusServiceUnavailable)
}

type catalogPage struct {
	Products []Product
	Message  string
}

func registerCatalog(mux *http.ServeMux, db *sql.DB) {
	show := func(w http.ResponseWriter, r *http.Request, status int, message string) {
		rows, err := db.QueryContext(r.Context(), "SELECT sku, price_kopecks, stock FROM products ORDER BY sku")
		if err != nil {
			catalogError(w, err)
			return
		}
		defer rows.Close()
		var products []Product
		for rows.Next() {
			var p Product
			if err := rows.Scan(&p.SKU, &p.Price, &p.Stock); err != nil {
				catalogError(w, err)
				return
			}
			products = append(products, p)
		}
		if err := rows.Err(); err != nil {
			catalogError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		if err := catalog.Execute(w, catalogPage{products, message}); err != nil {
			log.Print(err)
		}
	}
	mux.HandleFunc("GET /catalog", func(w http.ResponseWriter, r *http.Request) {
		show(w, r, http.StatusOK, "")
	})
	mux.HandleFunc("POST /imports", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		file, _, err := r.FormFile("prices")
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				http.Error(w, "форма больше 1 МиБ", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "требуется CSV в поле prices", http.StatusBadRequest)
			return
		}
		defer file.Close()
		updates, err := readPrices(file)
		if err != nil {
			show(w, r, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if err := writePrices(r.Context(), db, updates); err != nil {
			catalogError(w, err)
			return
		}
		http.Redirect(w, r, "/catalog", http.StatusSeeOther)
	})
}
