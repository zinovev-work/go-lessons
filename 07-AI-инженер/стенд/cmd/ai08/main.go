package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	documents = 40
	window    = 400
	overlap   = 50
)

type fragment struct {
	topic int
	body  string
	vec   string
}

func cut(text string) []string {
	runes := []rune(text)
	parts := make([]string, 0)
	for start := 0; start < len(runes); start += window - overlap {
		if len(runes)-start <= 500 {
			return append(parts, string(runes[start:]))
		}
		parts = append(parts, string(runes[start:start+window]))
	}
	return parts
}

func vector(topic int) string {
	var values [documents]int
	if topic >= 0 {
		values[topic] = 1
	}
	// An array of integers always has a JSON encoding.
	out, err := json.Marshal(values)
	if err != nil {
		log.Fatal(err)
	}
	return string(out)
}

func encodeAll(fragments []fragment) int32 {
	jobs := make(chan int, len(fragments))
	for i := range fragments {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	var active, peak atomic.Int32
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				n := active.Add(1)
				for prior := peak.Load(); n > prior && !peak.CompareAndSwap(prior, n); prior = peak.Load() {
				}
				time.Sleep(2 * time.Millisecond)
				fragments[i].vec = vector(fragments[i].topic)
				active.Add(-1)
			}
		}()
	}
	wg.Wait()
	return peak.Load()
}

func top(ctx context.Context, db *sql.DB, query, input string) ([]int, error) {
	rows, err := db.QueryContext(ctx, query, input)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int, 0, 5)
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

const textSearch = `SELECT id FROM fragments WHERE strpos(body,$1)>0 ORDER BY id LIMIT 5`
const exactSearch = `SELECT id FROM fragments ORDER BY embedding <-> $1::vector, id LIMIT 5`
const annSearch = `SELECT id FROM fragments ORDER BY embedding <-> $1::vector LIMIT 5`

func evaluate(ctx context.Context, db *sql.DB, count int) error {
	var lexical, semantic, hybrid int
	for i := range count {
		label := fmt.Sprintf("key-%02d", i)
		if i%2 != 0 {
			label = fmt.Sprintf("alias-%02d", i)
		}
		a, err := top(ctx, db, textSearch, label)
		if err != nil {
			return fmt.Errorf("text search: %w", err)
		}
		b, err := top(ctx, db, exactSearch, vector(i))
		if err != nil {
			return fmt.Errorf("exact search: %w", err)
		}
		c := slices.Clone(a)
		for _, id := range b {
			if !slices.Contains(c, id) {
				c = append(c, id)
			}
		}
		c = c[:min(5, len(c))]
		gold := 2*i + 1
		if slices.Contains(a, gold) {
			lexical++
		}
		if slices.Contains(b, gold) {
			semantic++
		}
		if slices.Contains(c, gold) {
			hybrid++
		}
	}
	fmt.Printf("recall@5 keyword=%d/%d vector=%d/%d hybrid=%d/%d\n", lexical, count, semantic, count, hybrid, count)
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai08 marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func run(project string) error {
	questions, word := 30, "прайс"
	switch project {
	case "marketplace":
	case "investor":
		questions, word = 25, "отчёт"
	default:
		return errors.New("unknown project")
	}
	dsn := os.Getenv("LAB_DSN")
	if dsn == "" {
		return errors.New("set lab_dsn")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	fragments := make([]fragment, 0, 2*documents)
	for i := range documents {
		prefix := fmt.Sprintf("key-%02d %s: ", i, word)
		body := []rune(strings.Repeat(prefix+"проверенный учебный текст. ", 30))
		for _, part := range cut(string(body[:720])) {
			fragments = append(fragments, fragment{topic: i, body: part})
		}
	}
	peak := encodeAll(fragments)
	fmt.Printf("project=%s documents=%d chunks=%d window=%d overlap=%d peak=%d\n",
		project, documents, len(fragments), window, overlap, peak)
	for i, f := range fragments {
		if _, err := db.ExecContext(ctx, `INSERT INTO fragments VALUES ($1,$2,$3::vector)`, i+1, f.body, f.vec); err != nil {
			return fmt.Errorf("insert fragment %d: %w", i, err)
		}
	}
	if err := evaluate(ctx, db, questions); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO fragments SELECT i, 'filler', $1::vector FROM generate_series($2,1000) AS i
	`, vector(-1), len(fragments)+1)
	if err != nil {
		return err
	}
	if err := measure(ctx, db, "exact"); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `CREATE INDEX fragments_hnsw ON fragments USING hnsw (embedding vector_l2_ops)`); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `SET enable_seqscan=off`); err != nil {
		return err
	}
	var plan string
	rows, err := db.QueryContext(ctx, "EXPLAIN "+annSearch, vector(0))
	if err != nil {
		return err
	}
	defer rows.Close()
	var usesIndex bool
	for rows.Next() {
		if err := rows.Scan(&plan); err != nil {
			return err
		}
		usesIndex = usesIndex || strings.Contains(plan, "fragments_hnsw")
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !usesIndex {
		return errors.New("query plan did not use the hnsw index")
	}
	fmt.Println("planner: fragments_hnsw")
	return measure(ctx, db, "hnsw")
}

func measure(ctx context.Context, db *sql.DB, label string) error {
	const trials = 30
	started := time.Now()
	for i := range trials {
		ids, err := top(ctx, db, annSearch, vector(i))
		if err != nil || len(ids) != 5 {
			return fmt.Errorf("%s query %d: %v (%d results)", label, i, err, len(ids))
		}
	}
	fmt.Printf("%s: rows=1000 trials=%d mean=%s\n", label, trials, (time.Since(started) / trials).Round(time.Microsecond))
	return nil
}
