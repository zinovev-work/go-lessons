package main

import (
	"database/sql"
	"errors"
	"log"
)

func closeResource(name string, closeFn func() error) {
	if err := closeFn(); err != nil {
		log.Printf("закрытие %s: %v", name, err)
	}
}

func rollback(tx *sql.Tx) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		log.Printf("откат транзакции: %v", err)
	}
}
