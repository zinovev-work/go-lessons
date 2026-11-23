package feed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestPages(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		cursor := r.URL.Query().Get("cursor")
		w.Header().Set("Content-Type", "application/json")
		t.Logf("GET %d cursor=%q", n, cursor)
		switch {
		case n == 1 && cursor == "":
			fmt.Fprint(w, `{"items":["A","B"],"cursor":"2"}`)
		case n == 2 && cursor == "2":
			w.WriteHeader(503)
			fmt.Fprint(w, `{"code":"busy"}`)
		case n == 3 && cursor == "2":
			fmt.Fprint(w, `{"items":["C"],"cursor":""}`)
		default:
			t.Error("неожиданный запрос")
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s := source{srv.URL, srv.Client(), wait}
	var current state
	err := s.scan(ctx, current, func(next state) error {
		current = next
		t.Logf("сохранено %v cursor=%q", next.IDs, next.Cursor)
		return nil
	})
	if err != nil || calls.Load() != 3 || !current.Done || !slices.Equal(current.IDs, []string{"A", "B", "C"}) {
		t.Fatal(current, err)
	}
}

func TestStop(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%t", stop), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(503)
				fmt.Fprint(w, `{"code":"busy"}`)
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			s := source{srv.URL, srv.Client(), wait}
			if stop {
				entered := make(chan struct{})
				go func() {
					select {
					case <-entered:
						cancel()
					case <-ctx.Done():
					}
				}()
				s.pause = func(ctx context.Context, d time.Duration) error {
					return wait(observedWait{ctx, entered}, time.Second)
				}
			}
			_, err := s.read(ctx, "2")
			t.Logf("обращений=%d ошибка=%v", calls.Load(), err)
			if stop {
				if calls.Load() != 1 || !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			} else if calls.Load() != 3 || err == nil || err.Error() != "HTTP 503: busy" {
				t.Fatal(err)
			}
		})
	}
}

type observedWait struct {
	context.Context
	started chan struct{}
}

func (c observedWait) Done() <-chan struct{} {
	close(c.started)
	return c.Context.Done()
}
