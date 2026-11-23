// Добавляется рядом с main.go в копии приложения Middle.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func serve(parent http.Handler, db *sql.DB, positions bool) error {
	mux := http.NewServeMux()
	mux.Handle("/", parent)
	profile := os.Getenv("SENIOR_PROFILE") == "1"
	if profile {
		mux.Handle("GET /debug/pprof/goroutine", pprof.Handler("goroutine"))
	}
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 400*time.Millisecond)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if positions {
		mux.HandleFunc("GET /positions/{id}", func(w http.ResponseWriter, r *http.Request) {
			account := r.PathValue("id")
			if account != "P1" && account != "P2" {
				http.NotFound(w, r)
				return
			}
			var count, cents int64
			err := db.QueryRowContext(r.Context(), "SELECT count(*),coalesce(sum(cash_kopecks),0) FROM imported_cash WHERE account=$1", account).Scan(&count, &cents)
			if err != nil {
				http.Error(w, "storage", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]any{"account": account, "count": count, "cents": cents}); err != nil {
				log.Print(err)
			}
		})
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	entry := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if profile {
			started := time.Now()
			defer func() {
				log.Printf("request_key=%q trace_id=%q method=%s path=%q start=%s duration=%s",
					r.Header.Get("Idempotency-Key"), r.Header.Get("X-Trace-ID"), r.Method, r.URL.Path,
					started.UTC().Format(time.RFC3339Nano), time.Since(started))
			}()
		}
		w.Header().Set("X-Instance", host)
		var delay time.Duration
		switch r.URL.Query().Get("slow") {
		case "1":
			delay = 100 * time.Millisecond
		case "drain":
			delay = time.Second
		case "overrun":
			delay = 6 * time.Second
		}
		if delay > 0 {
			log.Printf("slow request started delay=%s", delay)
			time.Sleep(delay)
		}
		mux.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: ":8080", Handler: entry, ReadHeaderTimeout: 3 * time.Second}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		timeout, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := srv.Shutdown(timeout); err != nil {
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
