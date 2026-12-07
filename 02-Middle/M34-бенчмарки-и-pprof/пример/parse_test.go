package report

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
)

type Summary struct {
	Rows  int
	Total int64
	Last  string
}

func summarize(data string, reuse bool) (Summary, error) {
	r := csv.NewReader(strings.NewReader(data))
	r.FieldsPerRecord = 2
	r.ReuseRecord = reuse
	var s Summary
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return s, nil
		}
		if err != nil {
			return Summary{}, err
		}
		n, err := strconv.ParseInt(row[1], 10, 64)
		if err != nil {
			return Summary{}, err
		}
		s.Rows++
		s.Last = row[0]
		s.Total += n
	}
}

func fixture() string {
	var b strings.Builder
	for i := 0; i < 10000; i++ {
		fmt.Fprintf(&b, "A%d,%d\n", i, i)
	}
	return b.String()
}

func TestSummary(t *testing.T) {
	for _, reuse := range []bool{false, true} {
		got, err := summarize(fixture(), reuse)
		if err != nil || got != (Summary{10000, 49995000, "A9999"}) {
			t.Fatal(got, err)
		}
		got, err = summarize("A,125\nB,?\n", reuse)
		if err == nil || got != (Summary{}) {
			t.Fatal("частичный результат", got, err)
		}
	}
}

func BenchmarkParse(b *testing.B) {
	data := fixture()
	for _, tc := range []struct {
		name  string
		reuse bool
	}{{"copy", false}, {"reuse", true}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for i := 0; i < b.N; i++ {
				got, err := summarize(data, tc.reuse)
				if err != nil || got.Rows != 10000 {
					b.Fatal(got, err)
				}
			}
		})
	}
}
