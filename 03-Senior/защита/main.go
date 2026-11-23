// Локальный стенд защиты. Запускается сценарием run.py.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type operation struct {
	ID      string
	Account string
	Cents   int64
}

type receipt struct {
	ID      string
	Account string
	Cents   int64
	LagMS   float64
}

func worker(mux *http.ServeMux, delay time.Duration) {
	var permits = make(chan struct{}, 1)
	mux.HandleFunc("POST /calculate", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		start := time.Now()
		permits <- struct{}{}
		wait := time.Since(start)
		time.Sleep(delay)
		<-permits
		log.Printf("traceparent=%s account=%s id=%s stage=calculate wait=%s elapsed=%s", r.Header.Get("traceparent"), r.URL.Query().Get("account"), id, wait, time.Since(start))
		// Одна операция журнала задаёт изменение остатка в копейках.
		n, err := strconv.ParseInt(r.URL.Query().Get("cents"), 10, 64)
		if err != nil {
			http.Error(w, "invalid cents", 400)
			return
		}
		fmt.Fprint(w, n)
	})
}

func traceID(bytes int) string {
	id := make([]byte, bytes)
	if _, err := rand.Read(id); err != nil {
		panic(err)
	}
	return hex.EncodeToString(id)
}

func gateway(mux *http.ServeMux, peers []string) {
	client := &http.Client{Timeout: 10 * time.Second}
	var next atomic.Uint64
	var mu sync.Mutex
	type key struct{ account, id string }
	applied := map[key]receipt{}
	balances := map[string]int64{}
	var balance int64
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		rows := make([]receipt, 0, len(applied))
		for _, row := range applied {
			rows = append(rows, row)
		}
		json.NewEncoder(w).Encode(map[string]any{"count": len(applied), "balance": balance, "accounts": balances, "records": rows})
	})
	mux.HandleFunc("POST /apply", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var op operation
		if err := json.NewDecoder(r.Body).Decode(&op); err != nil || op.ID == "" || op.Account == "" {
			http.Error(w, "invalid operation", 400)
			return
		}
		trace := traceID(16)
		first := int(next.Add(1) % uint64(len(peers)))
		for i := range peers {
			peer := peers[(first+i)%len(peers)]
			req, err := http.NewRequestWithContext(r.Context(), "POST", peer+"/calculate", nil)
			if err != nil {
				http.Error(w, "invalid peer", 500)
				return
			}
			parent := "00-" + trace + "-" + traceID(8) + "-01"
			req.Header.Set("traceparent", parent)
			q := req.URL.Query()
			q.Set("account", op.Account)
			q.Set("id", op.ID)
			q.Set("cents", strconv.FormatInt(op.Cents, 10))
			req.URL.RawQuery = q.Encode()
			resp, err := client.Do(req)
			if err != nil {
				log.Printf("traceparent=%s account=%s id=%s stage=retry peer=%s error=%v", parent, op.Account, op.ID, peer, err)
				continue
			}
			var delta int64
			_, err = fmt.Fscan(resp.Body, &delta)
			resp.Body.Close()
			if err != nil || resp.StatusCode != 200 {
				continue
			}
			mu.Lock()
			k := key{op.Account, op.ID}
			entry, exists := applied[k]
			if exists && entry.Cents != delta {
				mu.Unlock()
				http.Error(w, "conflicting operation", 409)
				return
			}
			if !exists {
				entry = receipt{op.ID, op.Account, delta, float64(time.Since(start).Microseconds()) / 1000}
				balance += delta
				balances[op.Account] += delta
				applied[k] = entry
			}
			mu.Unlock()
			w.Header().Set("X-Trace-ID", trace)
			log.Printf("traceparent=%s account=%s id=%s stage=applied peer=%s elapsed=%s", parent, op.Account, op.ID, peer, time.Since(start))
			json.NewEncoder(w).Encode(entry)
			return
		}
		http.Error(w, "workers unavailable", 503)
	})
}

func main() {
	role := flag.String("role", "worker", "worker or gateway")
	listen := flag.String("listen", "127.0.0.1:0", "local listen address")
	peers := flag.String("peers", "", "worker URLs")
	delay := flag.Duration("delay", 20*time.Millisecond, "calculation delay")
	flag.Parse()
	mux := http.NewServeMux()
	mux.Handle("GET /debug/pprof/goroutine", pprof.Handler("goroutine"))
	if *role == "worker" {
		worker(mux, *delay)
	} else {
		gateway(mux, strings.Split(*peers, ","))
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Fprintln(os.Stdout, "http://"+listener.Addr().String())
	log.Fatal(http.Serve(listener, mux))
}
