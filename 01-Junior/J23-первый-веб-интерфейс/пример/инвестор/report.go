package main

import (
	"errors"
	"fmt"
	"io"
	"strconv"

	"example.com/investor/tabular"
)

type Holding struct {
	Ticker   string
	Quantity int64
	Value    int64
}

type Snapshot struct {
	Positions []Holding
	Total     int64
}

func readReport(src io.Reader) (Snapshot, error) {
	rows, err := tabular.Read(src, []string{"ticker", "quantity", "price_kopecks"})
	if err != nil {
		return Snapshot{}, err
	}
	if len(rows) == 0 || len(rows) > 1000 {
		return Snapshot{}, errors.New("в отчёте нужно от 1 до 1000 позиций")
	}
	var result Snapshot
	seen := make(map[string]bool)
	for i, row := range rows {
		ticker := row[0]
		if ticker == "" || seen[ticker] {
			return Snapshot{}, fmt.Errorf("запись %d: нужен непустой уникальный тикер", i+2)
		}
		qty, err := strconv.ParseInt(row[1], 10, 64)
		if err != nil || qty < 0 || qty > 1000000 {
			return Snapshot{}, fmt.Errorf("запись %d: количество должно быть целым от 0 до 1000000", i+2)
		}
		price, err := strconv.ParseInt(row[2], 10, 64)
		if err != nil || price < 0 || price > 1000000000 {
			return Snapshot{}, fmt.Errorf("запись %d: цена должна быть целой от 0 до 1000000000 коп.", i+2)
		}
		seen[ticker] = true
		value := qty * price
		result.Positions = append(result.Positions, Holding{ticker, qty, value})
		result.Total += value
	}
	return result, nil
}
