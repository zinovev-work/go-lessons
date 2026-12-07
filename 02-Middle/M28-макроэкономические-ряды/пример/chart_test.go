package rates

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestChart(t *testing.T) {
	rates, err := Parse([]byte(`<rates><rate day="2025-01-10">10</rate><rate day="2025-01-14">11</rate><rate day="2025-01-16">0</rate></rates>`))
	if err != nil {
		t.Fatal(err)
	}
	zero, last := int64(0), int64(11000)
	days := []Observation{{"2025-01-09", nil}, {"2025-01-15", &zero}, {"2025-01-16", &last}}
	var result bytes.Buffer
	if err := Chart(&result, rates, days); err != nil {
		t.Fatal(err)
	}
	// Шкала X от 60 до 460, на семь суток. Первый замер ставки через сутки.
	for _, part := range []string{"M 117.1", "H 345.7", "H 460.0 V 120.0", "2025-01-15: 0 коп.", "2025-01-16: 11000 коп."} {
		if !strings.Contains(result.String(), part) {
			t.Fatal("потеряна точка", part)
		}
	}
	t.Log("точек стоимости", strings.Count(result.String(), "<circle"), "ступеней с изменением", strings.Count(result.String(), " V "))
	if p := os.Getenv("CHART_FILE"); p != "" {
		if err := os.WriteFile(p, result.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
	}
}
