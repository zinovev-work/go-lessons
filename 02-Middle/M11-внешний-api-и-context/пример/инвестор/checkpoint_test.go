package feed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestResume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "point.json")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		c := r.URL.Query().Get("cursor")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case n == 1 && c == "":
			fmt.Fprint(w, `{"items":["D1"],"cursor":"p2"}`)
		case n == 2 && c == "p2":
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			fmt.Fprint(w, `{"code":"rate_limit"}`)
		case n == 3 && c == "p2":
			fmt.Fprint(w, `{"items":["D1","D2"],"cursor":""}`)
		default:
			t.Error("неожиданная граница", c)
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s := source{srv.URL, srv.Client(), func(ctx context.Context, d time.Duration) error {
		t.Log("предложенная задержка", d)
		if d != time.Second {
			t.Fatalf("интервал %v", d)
		}
		cancel()
		return wait(ctx, d)
	}}
	save := func(next state) error { return writeState(path, next) }
	err := s.scan(ctx, state{}, save)
	point, readErr := readState(path)
	t.Log("остановка", point, err, "обращений", calls.Load())
	if !errors.Is(err, context.Canceled) || readErr != nil || calls.Load() != 2 || point.Cursor != "p2" || !slices.Equal(point.IDs, []string{"D1"}) {
		t.Fatal(err, readErr)
	}
	restart, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	s.pause = wait
	if err := s.scan(restart, point, save); err != nil {
		t.Fatal(err)
	}
	last, err := readState(path)
	t.Log("продолжение", last, "обращений", calls.Load())
	if err != nil || !last.Done || !slices.Equal(last.IDs, []string{"D1", "D2"}) || calls.Load() != 3 {
		t.Fatal(last, err)
	}
}

func TestRate(t *testing.T) {
	var calls atomic.Int32
	first := make(chan time.Time, 1)
	interval := make(chan time.Duration, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			first <- time.Now()
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			fmt.Fprint(w, `{"code":"rate_limit"}`)
			return
		}
		interval <- time.Since(<-first)
		fmt.Fprint(w, `{"items":[],"cursor":""}`)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	s := source{srv.URL, srv.Client(), wait}
	if _, err := s.read(ctx, "p2"); err != nil {
		t.Fatal(err)
	}
	elapsed := <-interval
	t.Log("не раньше секунды", elapsed >= time.Second, "обращений", calls.Load())
	if elapsed < time.Second || calls.Load() != 2 {
		t.Fail()
	}
}

func TestTimeout(t *testing.T) {
	var calls atomic.Int32
	stopped := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-r.Context().Done()
		close(stopped)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	s := source{srv.URL, srv.Client(), wait}
	_, err := s.read(ctx, "")
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("источник не остановился")
	}
	t.Log("дедлайн", errors.Is(err, context.DeadlineExceeded), "обращений", calls.Load())
	if !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 1 {
		t.Fatal(err)
	}
}

func TestUninterrupted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "" {
			fmt.Fprint(w, `{"items":["D1"],"cursor":"p2"}`)
			return
		}
		fmt.Fprint(w, `{"items":["D1","D2"],"cursor":""}`)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var last state
	s := source{srv.URL, srv.Client(), wait}
	if err := s.scan(ctx, state{}, func(next state) error { last = next; return nil }); err != nil {
		t.Fatal(err)
	}
	t.Log(last.IDs, last.Done)
	if !last.Done || !slices.Equal(last.IDs, []string{"D1", "D2"}) {
		t.Fatal(last)
	}
}
