package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
)

type stock struct {
	SKU     string
	Version int
	Amount  int
}
type feed struct {
	sync.Mutex
	latest   map[string]stock
	watchers map[chan stock]string
}

func (f *feed) events(w http.ResponseWriter, r *http.Request) {
	sku := r.URL.Query().Get("sku")
	ch := make(chan stock, 8)
	f.Lock()
	snapshot, ok := f.latest[sku]
	if ok {
		f.watchers[ch] = sku
	}
	f.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	defer func() { f.Lock(); delete(f.watchers, ch); f.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(event string, s stock) error {
		data, err := json.Marshal(s)
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return err
		}
		return http.NewResponseController(w).Flush()
	}
	if send("snapshot", snapshot) != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case item, open := <-ch:
			if !open || send("update", item) != nil {
				return
			}
		}
	}
}

func (f *feed) update(w http.ResponseWriter, r *http.Request) {
	var amount int
	if err := json.NewDecoder(r.Body).Decode(&amount); err != nil || amount < 0 {
		http.Error(w, "нужен остаток", 400)
		return
	}
	f.Lock()
	defer f.Unlock()
	s, ok := f.latest[r.PathValue("sku")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.Amount = amount
	s.Version++
	f.latest[s.SKU] = s
	if r.URL.Query().Get("quiet") != "1" {
		for ch, sku := range f.watchers {
			if sku == s.SKU {
				select {
				case ch <- s:
				default:
					delete(f.watchers, ch)
					close(ch)
				}
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	f := feed{latest: map[string]stock{"A": {"A", 10, 5}, "B": {"B", 10, 0}}, watchers: make(map[chan stock]string)}
	http.HandleFunc("GET /events", f.events)
	http.HandleFunc("POST /stock/{sku}", f.update)
	http.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "index.html") })
	log.Fatal(http.ListenAndServe("127.0.0.1:8094", nil))
}
