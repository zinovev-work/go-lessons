package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type Portfolio struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Cash     int64  `json:"cash_kopecks"`
	AAA      int64  `json:"aaa"`
}

type directory struct {
	mu         sync.Mutex
	items      map[string]Portfolio
	hasHistory map[string]bool
}

func initial() *directory {
	return &directory{
		items: map[string]Portfolio{
			"P1": {"P1", "Основной", "RUB", 51927, 5},
			"P2": {"P2", "Резерв", "RUB", 50000, 0},
		},
		hasHistory: map[string]bool{"P1": true, "P2": true},
	}
}

func send(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print(err)
	}
}
func fail(w http.ResponseWriter, status int, code string) {
	send(w, status, map[string]string{"code": code})
}

func readBody(w http.ResponseWriter, r *http.Request, value any) bool {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil || json.Unmarshal(b, value) != nil {
		fail(w, 400, "invalid_json")
		return false
	}
	return true
}

func (d *directory) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 2
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > 50 {
			fail(w, 400, "invalid_limit")
			return
		}
		limit = n
	}
	var ids []string
	for id, p := range d.items {
		if id > q.Get("after") && (q.Get("currency") == "" || q.Get("currency") == p.Currency) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	next := ""
	if len(ids) > limit {
		ids = ids[:limit]
		next = ids[limit-1]
	}
	rows := make([]Portfolio, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, d.items[id])
	}
	send(w, 200, map[string]any{"items": rows, "next": next})
}

func (d *directory) serve(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	id := r.PathValue("id")
	p, found := d.items[id]
	if id != "" && !found {
		fail(w, 404, "portfolio_not_found")
		return
	}
	switch r.Method {
	case "GET":
		if id == "" {
			d.list(w, r)
		} else {
			send(w, 200, p)
		}
	case "POST":
		var in struct{ ID, Name, Currency string }
		if !readBody(w, r, &in) {
			return
		}
		if !validID(in.ID) || strings.TrimSpace(in.Name) == "" || (in.Currency != "RUB" && in.Currency != "USD") {
			fail(w, 422, "invalid_portfolio")
			return
		}
		if _, ok := d.items[in.ID]; ok {
			fail(w, 409, "id_in_use")
			return
		}
		p = Portfolio{ID: in.ID, Name: in.Name, Currency: in.Currency}
		d.items[p.ID] = p
		w.Header().Set("Location", "/portfolios/"+p.ID)
		send(w, 201, p)
	case "PATCH":
		var in struct{ Name string }
		if !readBody(w, r, &in) {
			return
		}
		if strings.TrimSpace(in.Name) == "" {
			fail(w, 422, "invalid_name")
			return
		}
		p.Name = in.Name
		d.items[id] = p
		send(w, 200, p)
	case "DELETE":
		if d.hasHistory[id] {
			fail(w, 409, "has_operations")
			return
		}
		delete(d.items, id)
		w.WriteHeader(204)
	}
}

func validID(id string) bool {
	if len(id) < 2 || id[0] != 'P' {
		return false
	}
	for _, c := range id[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func routes(d *directory) http.Handler {
	mux := http.NewServeMux()
	for _, path := range []string{"GET /portfolios", "POST /portfolios", "GET /portfolios/{id}", "PATCH /portfolios/{id}", "DELETE /portfolios/{id}"} {
		mux.HandleFunc(path, d.serve)
	}
	mux.Handle("/docs/", http.StripPrefix("/docs", docsProxy()))
	return mux
}

func main() { log.Fatal(http.ListenAndServe(":8081", routes(initial()))) }
