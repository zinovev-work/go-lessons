package quotes

import (
	"errors"
	"time"
)

type Quote struct {
	Amount    int64
	Day       time.Time
	Confirmed bool
}
type Lookup func(string) (Quote, error)

func Cached(next Lookup) Lookup {
	values := make(map[string]Quote)
	return func(code string) (Quote, error) {
		if q, ok := values[code]; ok {
			return q, nil
		}
		q, err := next(code)
		if err == nil {
			values[code] = q
		}
		return q, err
	}
}

func Counted(next Lookup, count *int) Lookup {
	return func(code string) (Quote, error) { (*count)++; return next(code) }
}

// Обе даты обозначают начало календарного дня UTC.
func Recent(now time.Time, q Quote) bool {
	return !q.Day.After(now) && !q.Day.Before(now.AddDate(0, 0, -3))
}

func Select(history []Quote, day time.Time, allow func(Quote) bool) (Quote, error) {
	var result Quote
	ok := false
	for _, q := range history {
		if !q.Day.After(day) && allow(q) && (!ok || q.Day.After(result.Day)) {
			result = q
			ok = true
		}
	}
	if !ok {
		return Quote{}, errors.New("нет цены")
	}
	return result, nil
}
