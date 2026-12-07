package poll

import "testing"

func deviation(prices []int64, base int64) int64 {
	var total int64
	for _, price := range prices {
		delta := price - base
		total += delta * delta
	}
	return total
}

func BenchmarkValue(b *testing.B) {
	prices := make([]int64, 3*65536)
	for i := 0; i < len(prices); i += 3 {
		prices[i], prices[i+1], prices[i+2] = 100, 102, 99
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if total := deviation(prices, 100); total != 5*65536 {
			b.Fatalf("сумма квадратов %d", total)
		}
	}
}
