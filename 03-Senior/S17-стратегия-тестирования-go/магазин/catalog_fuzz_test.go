package main

import (
	"bytes"
	"encoding/csv"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func FuzzReadPrices(f *testing.F) {
	for _, input := range []string{"sku,price_kopecks\nA,125\n", "sku,price_kopecks\n\"чай, зелёный\",299\n", "sku,price_kopecks\nA,-1\n", "sku,price_kopecks\n,10\n", ""} {
		f.Add(input)
	}
	f.Add("sku,price_kopecks\n\"a\r\r\nb\",1\n")
	f.Fuzz(func(t *testing.T, input string) {
		updates, err := readPrices(strings.NewReader(input))
		if err != nil {
			if len(updates) != 0 {
				t.Fatal("partial prices")
			}
			return
		}
		records := [][]string{{"sku", "price_kopecks"}}
		for _, row := range updates {
			if row.price < 0 || row.sku == "" {
				t.Fatalf("invalid row: %+v", row)
			}
			records = append(records, []string{row.sku, strconv.FormatInt(row.price, 10)})
		}
		var encoded bytes.Buffer
		if err := csv.NewWriter(&encoded).WriteAll(records); err != nil {
			t.Fatal(err)
		}
		// Reader converts each physical CRLF to LF, including inside quoted fields.
		wire := bytes.ReplaceAll(encoded.Bytes(), []byte("\n"), []byte("\r\n"))
		repeated, err := readPrices(bytes.NewReader(wire))
		if err != nil || !slices.Equal(updates, repeated) {
			t.Fatalf("round-trip: %v %v", repeated, err)
		}
	})
}

func TestQuotedPrice(t *testing.T) {
	got, err := readPrices(strings.NewReader("sku,price_kopecks\n\"чай, зелёный\",299\n"))
	if err != nil || !slices.Equal(got, []priceRow{{"чай, зелёный", 299}}) {
		t.Fatalf("got %v %v", got, err)
	}
}
