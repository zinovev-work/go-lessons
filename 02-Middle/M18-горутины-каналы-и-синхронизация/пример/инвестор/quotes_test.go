package quotes

import (
	"context"
	"testing"
)

func TestPrices(t *testing.T) {
	prices := map[string]int64{"A": 1250, "B": 0, "C": 780}
	tickers := []string{"A", "B", "C"}
	out, done := Start(context.Background(), tickers, func(ticker string) int64 {
		return prices[ticker]
	})

	seen := make(map[string]bool)
	for quote := range out {
		want, ok := prices[quote.Ticker]
		if !ok || seen[quote.Ticker] || quote.Kopecks != want {
			t.Fatalf("лишний или неверный результат: %+v", quote)
		}
		seen[quote.Ticker] = true
	}
	<-done
	if len(seen) != len(tickers) {
		t.Fatalf("получено %d из %d", len(seen), len(tickers))
	}
}

func TestEmpty(t *testing.T) {
	out, done := Start(context.Background(), nil, func(string) int64 {
		t.Error("вызов для пустого набора")
		return 0
	})
	for quote := range out {
		t.Errorf("лишняя котировка %+v", quote)
	}
	<-done
}
