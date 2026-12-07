package main

import (
	"context"
	"database/sql"
	"errors"
)

var errKeyConflict = errors.New("ключ уже описывает другой заказ")

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func orderOnce(ctx context.Context, db *sql.DB, buyer, key string, in orderInput) (int64, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO attempts(buyer_id, request_key, sku, quantity)
		VALUES ($1,$2,$3,$4) ON CONFLICT (buyer_id,request_key) DO NOTHING`, buyer, key, in.SKU, in.Quantity)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	var id int64
	if n == 0 {
		var old orderInput
		err = tx.QueryRowContext(ctx, `SELECT sku, quantity, order_id FROM attempts
			WHERE buyer_id=$1 AND request_key=$2`, buyer, key).Scan(&old.SKU, &old.Quantity, &id)
		if err != nil {
			return 0, err
		}
		if old != in {
			return 0, errKeyConflict
		}
		return id, nil
	}
	id, err = insertOrder(ctx, tx, in)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE attempts SET order_id=$3
		WHERE buyer_id=$1 AND request_key=$2`, buyer, key, id)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
