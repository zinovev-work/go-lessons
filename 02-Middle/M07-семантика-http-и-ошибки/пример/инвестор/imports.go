package main

import (
	"errors"
	"net/http"
	"sync"
	"time"
)

type manifest struct {
	Key     string `json:"key"`
	File    string `json:"file"`
	Version int    `json:"version"`
}

var errChanged = errors.New("другое содержимое")

type receipt struct {
	input manifest
	id    int
}

func memoryReceipts() func(manifest) (int, error) {
	var mu sync.Mutex
	entries := map[string]receipt{}
	return func(in manifest) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		if old, ok := entries[in.Key]; ok {
			if old.input != in {
				return 0, errChanged
			}
			return old.id, nil
		}
		id := len(entries) + 1
		entries[in.Key] = receipt{in, id}
		return id, nil
	}
}

// One local session shares one request budget.
func budget() func() bool {
	var mu sync.Mutex
	var next time.Time
	return func() bool {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if now.Before(next) {
			return false
		}
		next = now.Add(time.Second)
		return true
	}
}

func imports(d *directory, allow func() bool, save func(manifest) (int, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer reader":
			fail(w, 403, "read_only")
			return
		case "Bearer demo":
		default:
			w.Header().Set("WWW-Authenticate", "Bearer")
			fail(w, 401, "session_required")
			return
		}
		if !allow() {
			w.Header().Set("Retry-After", "1")
			fail(w, 429, "rate_limit")
			return
		}
		id := r.PathValue("id")
		d.mu.Lock()
		_, ok := d.items[id]
		d.mu.Unlock()
		if !ok {
			fail(w, 404, "portfolio_not_found")
			return
		}
		if id != "P1" {
			fail(w, 403, "account_forbidden")
			return
		}
		var in manifest
		if !readBody(w, r, &in) {
			return
		}
		if in.Key == "" || in.File == "" {
			fail(w, 422, "invalid_manifest")
			return
		}
		if in.Version != 1 {
			fail(w, 409, "version_conflict")
			return
		}
		job, err := save(in)
		if errors.Is(err, errChanged) {
			fail(w, 409, "key_conflict")
			return
		}
		if err != nil {
			fail(w, 503, "storage")
			return
		}
		send(w, 200, map[string]int{"job_id": job})
	}
}
