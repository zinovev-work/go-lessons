package pgxstore

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrDuplicate = errors.New("запись с таким ключом уже существует")
	ErrRetryable = errors.New("временный конфликт транзакции, повтори позже")
	ErrBadCursor = errors.New("повреждённый курсор пагинации")
)

// BuildPoolConfig parses a Postgres DSN and applies production pool limits.
func BuildPoolConfig(dsn string, maxConns, minConns int32) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = minConns
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	return cfg, nil
}

// ClassifyPGError maps native pgconn.PgError SQLSTATE codes into domain errors.
func ClassifyPGError(err error) error {
	if err == nil {
		return nil
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pgErr.Code {
		case "23505": // unique_violation
			return fmt.Errorf("%s: %w", pgErr.ConstraintName, ErrDuplicate)
		case "40P01", "40001": // deadlock_detected, serialization_failure
			return fmt.Errorf("%s: %w", pgErr.Code, ErrRetryable)
		}
	}
	return err
}

// Cursor identifies the last visible item (created_at, id) for stable keyset pagination.
type Cursor struct {
	CreatedAt time.Time
	ID        int64
}

// EncodeCursor serializes (unix_nano, id) as URL-safe base64 without exposing SQL structure.
func EncodeCursor(c Cursor) string {
	raw := fmt.Sprintf("%d:%d", c.CreatedAt.UTC().UnixNano(), c.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeCursor validates and restores a keyset cursor.
func DecodeCursor(token string) (Cursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return Cursor{}, ErrBadCursor
	}
	left, right, ok := strings.Cut(string(b), ":")
	if !ok {
		return Cursor{}, ErrBadCursor
	}
	ns, err1 := strconv.ParseInt(left, 10, 64)
	id, err2 := strconv.ParseInt(right, 10, 64)
	if err1 != nil || err2 != nil || id <= 0 {
		return Cursor{}, ErrBadCursor
	}
	return Cursor{CreatedAt: time.Unix(0, ns).UTC(), ID: id}, nil
}

// OrderRow represents one row returned by keyset pagination or inserted via pgx.Batch.
type OrderRow struct {
	ID           int64
	SKU          string
	PriceKopecks int64
	CreatedAt    time.Time
}

// BuildInsertBatch queues multiple inserts into a single round-trip pgx.Batch.
func BuildInsertBatch(rows []OrderRow) *pgx.Batch {
	b := &pgx.Batch{}
	for _, r := range rows {
		b.Queue(
			"INSERT INTO orders (id, sku, price_kopecks, created_at) VALUES ($1, $2, $3, $4)",
			r.ID, r.SKU, r.PriceKopecks, r.CreatedAt.UTC(),
		)
	}
	return b
}

// KeysetPage returns up to limit rows strictly older than cur in (CreatedAt DESC, ID DESC) order.
func KeysetPage(all []OrderRow, cur *Cursor, limit int) (items []OrderRow, nextCursor string) {
	if limit <= 0 {
		return nil, ""
	}
	for _, r := range all {
		if cur != nil {
			if r.CreatedAt.After(cur.CreatedAt) {
				continue
			}
			if r.CreatedAt.Equal(cur.CreatedAt) && r.ID >= cur.ID {
				continue
			}
		}
		items = append(items, r)
		if len(items) == limit {
			break
		}
	}
	if len(items) == limit {
		last := items[len(items)-1]
		nextCursor = EncodeCursor(Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}
	return items, nextCursor
}
