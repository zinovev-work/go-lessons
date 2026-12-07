// Опыт с пулом на десяти одновременных операциях. Требуется пустая учебная БД.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type sample struct {
	latency, sqlTime time.Duration
	err              error
}

func apply(ctx context.Context, db *sql.DB, project, mode string, id int) (result sample) {
	start := time.Now()
	defer func() { result.latency = time.Since(start) }()
	if mode == "outside" {
		time.Sleep(80 * time.Millisecond)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		result.err = err
		return
	}
	defer tx.Rollback()
	if mode == "inside" {
		time.Sleep(80 * time.Millisecond)
	}
	startSQL := time.Now()
	amount := -2
	if project == "invest" {
		amount = 70 + id
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO effects(id,account,delta) VALUES ($1,$2,$3)", id, 1+id%2, amount)
	if err == nil {
		err = tx.Commit()
	}
	result.sqlTime = time.Since(startSQL)
	result.err = err
	return
}

func run() error {
	if len(os.Args) != 3 || (os.Args[1] != "shop" && os.Args[1] != "invest") ||
		(os.Args[2] != "inside" && os.Args[2] != "outside") {
		return fmt.Errorf("параметры: shop/invest inside/outside")
	}
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(2)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Две попытки удерживаются вместе, чтобы создать оба соединения до измерения.
	a, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	b, err := db.Conn(ctx)
	if err != nil {
		a.Close()
		return err
	}
	a.Close()
	b.Close()
	if _, err = db.ExecContext(ctx, "CREATE TABLE effects(id integer PRIMARY KEY, account integer, delta integer)"); err != nil {
		return err
	}
	ready := make(chan struct{})
	done := make(chan sample, 10)
	for id := 0; id < 10; id++ {
		go func(id int) { <-ready; done <- apply(ctx, db, os.Args[1], os.Args[2], id) }(id)
	}
	before := db.Stats()
	close(ready)
	var lat, sqlTimes []time.Duration
	var failures int
	var firstErr error
	for i := 0; i < 10; i++ {
		s := <-done
		if s.err != nil {
			failures++
			if firstErr == nil {
				firstErr = s.err
			}
			continue
		}
		lat = append(lat, s.latency)
		sqlTimes = append(sqlTimes, s.sqlTime)
	}
	after := db.Stats()
	if firstErr != nil {
		return fmt.Errorf("completed=%d errors=%d: %w", len(lat), failures, firstErr)
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	sort.Slice(sqlTimes, func(i, j int) bool { return sqlTimes[i] < sqlTimes[j] })
	fmt.Printf("completed=%d errors=0 p95=%s p99=%s sql_max=%s wait_count=%d wait_total=%s\n", len(lat), lat[int(math.Ceil(.95*float64(len(lat))))-1].Round(time.Millisecond), lat[len(lat)-1].Round(time.Millisecond), sqlTimes[len(sqlTimes)-1].Round(time.Millisecond), after.WaitCount-before.WaitCount, (after.WaitDuration - before.WaitDuration).Round(time.Millisecond))
	rows, err := db.QueryContext(ctx, "SELECT account, array_to_string(array_agg(id ORDER BY id),','), sum(delta) FROM effects GROUP BY account ORDER BY account")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var account, total int
		var ids string
		if err := rows.Scan(&account, &ids, &total); err != nil {
			return err
		}
		fmt.Printf("account=%d ids=%s delta=%d\n", account, ids, total)
	}
	return rows.Err()
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
