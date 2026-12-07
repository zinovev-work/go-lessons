package main

import (
	"context"
	price "example.com/prices/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"slices"
	"testing"
	"time"
)

type observed struct {
	sku    string
	amount int64
	found  bool
}

func TestCatalog(t *testing.T) {
	server := catalog{amounts: map[string]int64{"A": 199, "ZERO": 0}}
	reply, err := server.GetPrices(context.Background(), &price.PricesRequest{Sku: []string{"A", "ZERO", "Q", "A"}})
	if err != nil {
		t.Fatal(err)
	}
	var rows []observed
	for _, p := range reply.Prices {
		rows = append(rows, observed{p.Sku, p.AmountKopecks, p.Found})
	}
	want := []observed{{"A", 199, true}, {"ZERO", 0, true}, {"Q", 0, false}, {"A", 199, true}}
	t.Log(rows)
	if !slices.Equal(rows, want) {
		t.Fatal("потеряна кратность, порядок или признак наличия")
	}
	_, err = server.GetPrices(context.Background(), &price.PricesRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	t.Log("пустой пакет", status.Code(err))
}
func TestCancelledSource(t *testing.T) {
	server := catalog{delay: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := server.GetPrices(ctx, &price.PricesRequest{Sku: []string{"A"}}); done <- err }()
	cancel()
	select {
	case err := <-done:
		if status.Code(err) != codes.Canceled {
			t.Fatal(err)
		}
		t.Log("обработчик вышел", status.Code(err))
	case <-time.After(2 * time.Second):
		t.Fatal("обработчик продолжил ожидать источник")
	}
}
