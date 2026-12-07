package pool

import (
	"context"
	"sync"
)

type Price struct {
	SKU    string
	Amount int64
}

func Start(ctx context.Context, skus []string, lookup func(context.Context, string) int64) (<-chan Price, <-chan struct{}) {
	jobs := make(chan string)
	out := make(chan Price)
	done := make(chan struct{})
	var group sync.WaitGroup
	group.Add(1)
	go func() {
		defer group.Done()
		defer close(jobs)
		for _, sku := range skus {
			select {
			case jobs <- sku:
			case <-ctx.Done():
				return
			}
		}
	}()
	for i := 0; i < 3; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for sku := range jobs {
				result := Price{sku, lookup(ctx, sku)}
				select {
				case out <- result:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() { group.Wait(); close(out); close(done) }()
	return out, done
}
