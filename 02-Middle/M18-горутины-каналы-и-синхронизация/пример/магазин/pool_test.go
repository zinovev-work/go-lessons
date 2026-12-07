package pool

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestLimit(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%v", stop), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var mu sync.Mutex
			active, peak := 0, 0
			started := make(chan struct{}, 10)
			gate := make(chan struct{})
			lookup := func(ctx context.Context, sku string) int64 {
				mu.Lock()
				active++
				if active > peak {
					peak = active
				}
				mu.Unlock()
				started <- struct{}{}
				select {
				case <-gate:
				case <-ctx.Done():
				}
				mu.Lock()
				active--
				mu.Unlock()
				return int64(sku[0])
			}
			skus := []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J"}
			out, done := Start(ctx, skus, lookup)
			for i := 0; i < 3; i++ {
				select {
				case <-started:
				case <-ctx.Done():
					t.Fatal("не стартовали три вызова")
				}
			}
			if stop {
				cancel()
			} else {
				close(gate)
			}
			seen := make(map[string]bool)
			if !stop {
				for p := range out {
					if p.Amount != int64(p.SKU[0]) || seen[p.SKU] {
						t.Fatal(p)
					}
					seen[p.SKU] = true
				}
				if len(seen) != 10 {
					t.Fatal(seen)
				}
			}
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("работники остались после отмены")
			}
			mu.Lock()
			defer mu.Unlock()
			if active != 0 || peak != 3 {
				t.Fatal(active, peak)
			}
			t.Log("пик", peak, "активно", active, "прочитано", len(seen))
		})
	}
}
