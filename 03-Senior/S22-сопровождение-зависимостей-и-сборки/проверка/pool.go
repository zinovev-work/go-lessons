package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(2)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	start := make(chan struct{})
	errors := make(chan error, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			var value int
			err := db.QueryRowContext(ctx, "SELECT 125 FROM pg_sleep(0.01)").Scan(&value)
			if err == nil && value != 125 {
				err = fmt.Errorf("unexpected value %d", value)
			}
			errors <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			log.Fatal(err)
		}
	}
	stats := db.Stats()
	fmt.Printf("completed=10 max_open=%d waits=%d wait_ms=%.1f\n", stats.MaxOpenConnections, stats.WaitCount, float64(stats.WaitDuration.Microseconds())/1000)
}
