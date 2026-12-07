package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type deposit struct {
	id   string
	cash int64
}

var errFile = errors.New("invalid_file")
var errKey = errors.New("key_conflict")
var errOp = errors.New("operation_conflict")

func parse(body []byte) ([]deposit, error) {
	rows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	if err != nil || len(rows) < 2 || len(rows[0]) != 2 || rows[0][0] != "op_id" || rows[0][1] != "cash_kopecks" {
		return nil, errFile
	}
	var ops []deposit
	for _, row := range rows[1:] {
		n, err := strconv.ParseInt(row[1], 10, 64)
		if err != nil || n < 1 || row[0] == "" {
			return nil, errFile
		}
		ops = append(ops, deposit{row[0], n})
	}
	return ops, nil
}

func apply(ctx context.Context, db *sql.DB, account, key string, body []byte) (int64, error) {
	ops, err := parse(body)
	if err != nil {
		return 0, err
	}
	hash := sha256.Sum256(body)
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var job int64
	err = tx.QueryRowContext(ctx, `INSERT INTO import_jobs(account,request_key,digest)
		VALUES($1,$2,$3) ON CONFLICT(account,request_key) DO NOTHING RETURNING id`, account, key, hash[:]).Scan(&job)
	if errors.Is(err, sql.ErrNoRows) {
		var previous []byte
		err = tx.QueryRowContext(ctx, "SELECT id,digest FROM import_jobs WHERE account=$1 AND request_key=$2", account, key).Scan(&job, &previous)
		if err != nil {
			return 0, err
		}
		if !bytes.Equal(hash[:], previous) {
			return 0, errKey
		}
		return job, nil
	}
	if err != nil {
		return 0, err
	}
	for _, op := range ops {
		var stored int64
		err = tx.QueryRowContext(ctx, `INSERT INTO imported_cash AS c VALUES('demo',$1,$2,$3)
			ON CONFLICT(source,account,op_id) DO UPDATE SET cash_kopecks=c.cash_kopecks
			WHERE c.cash_kopecks=excluded.cash_kopecks RETURNING cash_kopecks`, account, op.id, op.cash).Scan(&stored)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, errOp
		}
		if err != nil {
			return 0, err
		}
	}
	return job, tx.Commit()
}
func message(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Print(err)
	}
}
func handler(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /portfolios/{id}/imports", func(w http.ResponseWriter, r *http.Request) {
		fail := func(n int, code string) { message(w, n, map[string]string{"code": code}) }
		accounts := map[string]string{"Bearer demo": "P1", "Bearer reserve": "P2"}
		a := accounts[r.Header.Get("Authorization")]
		if a == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			fail(401, "session_required")
			return
		}
		if a != r.PathValue("id") {
			fail(403, "account_forbidden")
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			fail(400, "missing_key")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
		if err != nil {
			fail(400, "invalid_body")
			return
		}
		id, err := apply(r.Context(), db, a, key, body)
		switch {
		case errors.Is(err, errFile):
			fail(422, "invalid_file")
		case errors.Is(err, errKey), errors.Is(err, errOp):
			fail(409, err.Error())
		case err != nil:
			log.Print(err)
			fail(503, "storage")
		default:
			message(w, 200, map[string]int64{"job_id": id})
		}
	})
	return mux
}
func main() {
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	log.Fatal(http.ListenAndServe("127.0.0.1:8082", handler(db)))
}
