package s13

import "testing"

var (
	catalog = NewQuotes(Prices)
	order   = NewAccount(1, 500)
)

func TestSameValues(t *testing.T) {
	wide, short := NewReports(), NewReports()
	for id := 1; id <= 1000; id++ {
		o := NewAccount(id, 20)
		ValueWide(catalog, wide, o)
		ValueShort(catalog, short, o)
	}
	for id := 1; id <= 1000; id++ {
		if wide.Total(id) != 656143 || short.Total(id) != 656143 {
			t.Fatalf("счёт %d: wide=%d short=%d", id, wide.Total(id), short.Total(id))
		}
	}
	t.Logf("счетов: %d, стоимость счёта 7: %d коп.", short.Len(), short.Total(7))
}

func BenchmarkWide(b *testing.B) {
	r := NewReports()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			ValueWide(catalog, r, order)
		}
	})
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "счетов/с")
}

func BenchmarkShort(b *testing.B) {
	r := NewReports()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			ValueShort(catalog, r, order)
		}
	})
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "счетов/с")
}

func TestQuoteChanges(t *testing.T) {
	c := NewQuotes(map[string]int64{"ALFA": 1209, "BETA": 350, "ZEN": 1250, "SBER": 99})
	r := NewReports()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			c.Set("ALFA", int64(1209+i))
		}
		close(done)
	}()
	for i := 0; i < 1000; i++ {
		ValueShort(c, r, order)
	}
	<-done
}
