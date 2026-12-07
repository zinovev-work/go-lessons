package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
)

type reader func(context.Context) (int64, error)
type implementation func(context.Context, reader, int64) (int64, error)

func compute(ctx context.Context, value reader, adjustment int64) (int64, error) {
	amount, err := value(ctx)
	if err != nil {
		return 0, fmt.Errorf("read amount: %w", err)
	}
	return amount + adjustment, nil
}

func losesContext(_ context.Context, value reader, adjustment int64) (int64, error) {
	return compute(context.Background(), value, adjustment)
}

func losesMinorUnits(ctx context.Context, value reader, adjustment int64) (int64, error) {
	amount, err := compute(ctx, value, adjustment)
	return amount / 100 * 100, err
}

func contextCheck(fn implementation) bool {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := fn(ctx, func(received context.Context) (int64, error) { return 0, received.Err() }, 0)
	return errors.Is(err, context.Canceled)
}

func moneyCheck(fn implementation) bool {
	got, err := fn(context.Background(), func(context.Context) (int64, error) { return 12501, nil }, 6)
	return err == nil && got == 12507
}

func pathsCheck(paths []string) bool {
	return slices.Equal(paths, []string{"record.go"})
}

func run(project string) error {
	if project != "marketplace" && project != "investor" {
		return errors.New("unknown project")
	}
	fmt.Printf("project=%s control=context-and-money\n", project)
	fmt.Printf("control context=%t money=%t\n", contextCheck(compute), moneyCheck(compute))
	fmt.Printf("lost context: acceptance=%t\n", contextCheck(losesContext))
	fmt.Printf("lost kopecks: acceptance=%t\n", moneyCheck(losesMinorUnits))
	fmt.Printf("extra file: allowed-paths=%t\n", pathsCheck([]string{"record.go", "scratch.txt"}))
	if contextCheck(losesContext) || moneyCheck(losesMinorUnits) || pathsCheck([]string{"record.go", "scratch.txt"}) {
		return errors.New("acceptance test missed a seeded defect")
	}

	type note struct {
		name  string
		model bool
	}
	review := []note{
		{name: "lost context", model: true},
		{name: "money", model: true},
		{name: "extra file"},
		{name: "weak assertion"},
		{name: "undeclared network dependency", model: true},
	}
	var judged int
	for _, n := range review {
		if n.model {
			judged++
		}
		fmt.Printf("review %s: human=true model-fixture=%t\n", n.name, n.model)
	}
	fmt.Printf("findings human=%d/5 model-fixture=%d/5\n", len(review), judged)
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai20 marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
