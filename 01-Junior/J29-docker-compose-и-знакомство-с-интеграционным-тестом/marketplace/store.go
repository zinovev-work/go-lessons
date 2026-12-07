package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Line struct {
	SKU string
	Qty int64
}

var errUnavailable = errors.New("недостаточный остаток или неизвестный товар")

// reserve commits the entire basket together.
func reserve(ctx context.Context, db *sql.DB, lines []Line) error {
	if len(lines) == 0 {
		return errors.New("пустая корзина")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, line := range lines {
		if line.Qty < 1 {
			return fmt.Errorf("количество должно быть положительным: %d", line.Qty)
		}
		result, err := tx.ExecContext(ctx,
			"UPDATE products SET stock = stock - $1 WHERE sku = $2 AND stock >= $1",
			line.Qty, line.SKU)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("%s: %w", line.SKU, errUnavailable)
		}
	}
	return tx.Commit()
}
