package rates

import "testing"

func TestDates(t *testing.T) {
	rows, err := Parse([]byte(`<rates><rate day="2025-01-14">11</rate><rate day="2025-01-10">10</rate></rates>`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		day, origin string
		rate        int
	}{{"2025-01-09", "", 0}, {"2025-01-13", "2025-01-10", 10}, {"2025-01-14", "2025-01-14", 11}} {
		r, ok := At(rows, tc.day)
		if ok != (tc.origin != "") || r.Day != tc.origin || r.Value != tc.rate {
			t.Fatal(tc, r, ok)
		}
		t.Log(tc.day, r.Day, r.Value, ok)
	}
	if _, err := Parse([]byte(`<rates><rate day="2025-02-30">0</rate></rates>`)); err == nil {
		t.Fatal("неверный день")
	}
}
