package returns

import (
	"errors"
	"math"
	"time"
)

type Period struct {
	Open, Close int64
	Valued      bool
}

func TWR(periods []Period) (float64, error) {
	factor := 1.0
	if len(periods) == 0 {
		return 0, errors.New("нет подпериодов")
	}
	for _, p := range periods {
		if !p.Valued || p.Open <= 0 || p.Close < 0 {
			return 0, errors.New("нет базы для расчёта")
		}
		factor *= float64(p.Close) / float64(p.Open)
	}
	return factor - 1, nil
}

type Flow struct {
	Date   time.Time
	Amount int64
}

// XIRR для одного вложения и последующих поступлений. Даты в UTC, год из 365 дней.
func XIRR(flows []Flow, low, high float64) (float64, error) {
	if len(flows) < 2 || flows[0].Amount >= 0 || low <= -1 || low >= high {
		return 0, errors.New("неверная база")
	}
	for _, f := range flows[1:] {
		if f.Amount <= 0 || !f.Date.After(flows[0].Date) {
			return 0, errors.New("нужны поступления после вложения")
		}
	}
	npv := func(rate float64) float64 {
		total := float64(flows[0].Amount)
		for _, f := range flows[1:] {
			years := f.Date.Sub(flows[0].Date).Hours() / (24 * 365)
			total += float64(f.Amount) / math.Pow(1+rate, years)
		}
		return total
	}
	if npv(low) < 0 || npv(high) > 0 {
		return 0, errors.New("корень вне интервала")
	}
	for i := 0; i < 100; i++ {
		mid := (low + high) / 2
		if math.Abs(npv(mid)) < 1e-8 {
			return mid, nil
		}
		if npv(mid) > 0 {
			low = mid
		} else {
			high = mid
		}
	}
	return 0, errors.New("не достигнута точность")
}
