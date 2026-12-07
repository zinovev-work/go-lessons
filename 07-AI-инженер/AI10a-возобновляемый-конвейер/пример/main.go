package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	log.SetFlags(0)
	stopAfterCommit := flag.Bool("stop-after-commit", false, "exit before acknowledging a new entry")
	flag.Parse()
	if flag.NArg() != 2 {
		log.Fatal("usage: worker [-stop-after-commit] batch line")
	}
	line, err := strconv.Atoi(flag.Arg(1))
	if err != nil || line < 1 {
		log.Fatal("line must be a positive integer")
	}
	key := lineKey{batch: flag.Arg(0), line: line}
	stop, err := run(key, *stopAfterCommit)
	if err != nil {
		log.Fatal(err)
	}
	if stop {
		os.Exit(75)
	}
}

func run(key lineKey, stopAfterCommit bool) (_ bool, err error) {
	dsn := os.Getenv("IMPORT_DSN")
	if dsn == "" {
		return false, errors.New("set the import database connection string")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return false, fmt.Errorf("open import database: %w", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close import database: %w", closeErr))
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := apply(ctx, db, key)
	if err != nil {
		return false, err
	}
	fmt.Printf("line=%d result=%s\n", key.line, result)
	if result == waiting {
		return false, nil
	}
	if stopAfterCommit && result == posted {
		fmt.Println("stopped after commit and before ack")
		return true, nil
	}
	if err := acknowledge(ctx, db, key); err != nil {
		return false, err
	}
	fmt.Printf("line=%d ack=true\n", key.line)
	return false, nil
}
