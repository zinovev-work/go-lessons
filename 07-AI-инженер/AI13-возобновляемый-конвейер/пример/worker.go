package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type lineKey struct {
	batch string
	line  int
}

type outcome string

const (
	waiting  outcome = "waiting"
	posted   outcome = "posted"
	replayed outcome = "replayed"
)

func apply(ctx context.Context, db *sql.DB, key lineKey) (_ outcome, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin import: %w", err)
	}
	defer func() {
		rollbackErr := tx.Rollback()
		if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("rollback import: %w", rollbackErr))
		}
	}()

	var revision int
	var amount int64
	var postedRevision sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT revision, amount, posted_revision
		FROM import_line
		WHERE batch_id = $1 AND line_no = $2
		FOR UPDATE
	`, key.batch, key.line).Scan(&revision, &amount, &postedRevision)
	if err != nil {
		return "", fmt.Errorf("lock import line: %w", err)
	}
	if postedRevision.Valid {
		return replayed, nil
	}

	var approved bool
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (
		    SELECT 1 FROM review_decision
		    WHERE batch_id = $1 AND line_no = $2 AND revision = $3
		)
	`, key.batch, key.line, revision).Scan(&approved)
	if err != nil {
		return "", fmt.Errorf("check review: %w", err)
	}
	if !approved {
		return waiting, nil
	}

	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO ledger (batch_id, line_no, revision, amount) VALUES ($1, $2, $3, $4)`,
		key.batch,
		key.line,
		revision,
		amount,
	)
	if err != nil {
		return "", fmt.Errorf("insert ledger entry: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE import_line SET posted_revision = revision
		WHERE batch_id = $1 AND line_no = $2
	`, key.batch, key.line)
	if err != nil {
		return "", fmt.Errorf("mark posted revision: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit import: %w", err)
	}
	return posted, nil
}

func acknowledge(ctx context.Context, db *sql.DB, key lineKey) error {
	result, err := db.ExecContext(ctx, `
		UPDATE import_line SET acknowledged = true
		WHERE batch_id = $1 AND line_no = $2 AND posted_revision IS NOT NULL
	`, key.batch, key.line)
	if err != nil {
		return fmt.Errorf("acknowledge import: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count acknowledgements: %w", err)
	}
	if count != 1 {
		return errors.New("acknowledge import: posted line is missing")
	}
	return nil
}
