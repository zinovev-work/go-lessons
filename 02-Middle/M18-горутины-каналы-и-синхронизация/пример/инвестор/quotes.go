package quotes

import (
	"context"
	"sync"
)

type Quote struct {
	Ticker  string
	Kopecks int64
}

// Start рассчитывает цены тремя работниками. price выполняет только локальное вычисление.
// Читатель получает результаты из out. Закрытие done означает завершение всей группы.
func Start(ctx context.Context, tickers []string, price func(string) int64) (out <-chan Quote, done <-chan struct{}) {
	jobs := make(chan string)
	results := make(chan Quote)
	stopped := make(chan struct{})

	var group sync.WaitGroup
	group.Add(1)
	go func() {
		defer group.Done()
		defer close(jobs)
		for _, ticker := range tickers {
			select {
			case jobs <- ticker:
			case <-ctx.Done():
				return
			}
		}
	}()

	for i := 0; i < 3; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for ticker := range jobs {
				quote := Quote{Ticker: ticker, Kopecks: price(ticker)}
				results <- quote
			}
		}()
	}

	go func() {
		group.Wait()
		close(results)
		close(stopped)
	}()
	return results, stopped
}
