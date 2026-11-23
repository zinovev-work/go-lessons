package quotes

import (
	"errors"
	"testing"
	"time"
)

func TestLookup(t *testing.T) {
	day := time.Date(2025, 2, 28, 0, 0, 0, 0, time.UTC)
	history := []Quote{{199, day.AddDate(0, 0, -4), true}, {209, day.AddDate(0, 0, -3), false}}
	all, err := Select(history, day, func(Quote) bool { return true })
	if err != nil || all.Amount != 209 || !Recent(day, all) {
		t.Fatal(all, err)
	}
	confirmed, err := Select(history, day, func(q Quote) bool { return q.Confirmed })
	if err != nil || confirmed.Amount != 199 || Recent(day, confirmed) {
		t.Fatal(confirmed, err)
	}
	client, source := 0, 0
	miss := errors.New("пропуск")
	read := Counted(Cached(Counted(func(code string) (Quote, error) {
		if code != "A" {
			return Quote{}, miss
		}
		return all, nil
	}, &source)), &client)
	for i := 0; i < 2; i++ {
		q, err := read("A")
		if err != nil || q != all {
			t.Fatal(q, err)
		}
	}
	if client != 2 || source != 1 {
		t.Fatal(client, source)
	}
	t.Log("обращения", client, source)
	if _, err := read("missing"); !errors.Is(err, miss) {
		t.Fatal(err)
	}
	t.Log("цены", all.Amount, confirmed.Amount)
}
