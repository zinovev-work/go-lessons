package returns

import (
	"math"
	"testing"
	"time"
)

func TestBoundary(t *testing.T) {
	p := []Period{{100, 110, true}, {220, 231, true}}
	r, err := TWR(p)
	if err != nil || math.Abs(r-.155) > 1e-9 {
		t.Fatal(r, err)
	}
	t.Logf("результат=%d TWR=%.2f%%", 231-100-110, 100*r)
	p[0].Valued = false
	if _, err = TWR(p); err == nil {
		t.Fatal("пропуск принят")
	}
	day := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	flows := []Flow{{day, -100}, {day.AddDate(0, 0, 365), 110}}
	for _, days := range []int{365, 730} {
		flows[1].Date = day.AddDate(0, 0, days)
		r, err := XIRR(flows, -0.5, 1)
		residual := -100 + 110/math.Pow(1+r, float64(days)/365)
		if err != nil || math.Abs(residual) > 1e-7 {
			t.Fatal(r, residual, err)
		}
		t.Logf("дней=%d ставка=%.4f%%", days, 100*r)
	}
	flows[0].Amount = 100
	if _, err = XIRR(flows, 0, 1); err == nil {
		t.Fatal("потоки одного знака")
	}
}
