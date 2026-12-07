package main

import (
	"bytes"
	"encoding/csv"
	"math/big"
	"slices"
	"strconv"
	"testing"
)

// Sum the fees as nonnegative minor units without overflow.
func feeTotal(ops []deposit) *big.Int {
	total := new(big.Int)
	for _, op := range ops {
		total.Add(total, big.NewInt(op.cash))
	}
	return total
}

func FuzzFees(f *testing.F) {
	f.Add("op_id,cash_kopecks\nD1,70\nD2,30\n")
	f.Add("op_id,cash_kopecks\nD1,-1\n")
	f.Add("")
	f.Add("op_id,cash_kopecks\n\"a\r\r\nb\",1\n")
	f.Fuzz(func(t *testing.T, input string) {
		ops, err := parse([]byte(input))
		if err != nil {
			if len(ops) != 0 {
				t.Fatal("partial import")
			}
			return
		}
		reversed := slices.Clone(ops)
		slices.Reverse(reversed)
		records := [][]string{{"op_id", "cash_kopecks"}}
		for _, op := range reversed {
			if op.cash <= 0 || op.id == "" {
				t.Fatalf("invalid operation: %+v", op)
			}
			records = append(records, []string{op.id, strconv.FormatInt(op.cash, 10)})
		}
		var buf bytes.Buffer
		if err := csv.NewWriter(&buf).WriteAll(records); err != nil {
			t.Fatal(err)
		}
		// Preserve embedded CRs when Reader normalizes physical line endings.
		wire := bytes.ReplaceAll(buf.Bytes(), []byte("\n"), []byte("\r\n"))
		back, err := parse(wire)
		if err != nil || !slices.Equal(reversed, back) || feeTotal(ops).Cmp(feeTotal(back)) != 0 {
			t.Fatalf("changed operations: %v %v", back, err)
		}
	})
}

func TestFees(t *testing.T) {
	got, err := parse([]byte("op_id,cash_kopecks\nD1,70\nD2,30\n"))
	if err != nil || !slices.Equal(got, []deposit{{"D1", 70}, {"D2", 30}}) || feeTotal(got).String() != "100" {
		t.Fatalf("got %v err %v", got, err)
	}
}
