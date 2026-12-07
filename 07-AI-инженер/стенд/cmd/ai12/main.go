package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type proposal struct {
	Page   int
	Fields []string
}

func load(directory, name string) ([]proposal, error) {
	data, err := os.ReadFile(filepath.Join(directory, name+".json"))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	rows := make([]proposal, 0)
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("decode %s: %w", name, err)
	}
	return rows, nil
}

func identity(p proposal) string {
	return fmt.Sprintf("%d:%s", p.Page, strings.Join(p.Fields, " "))
}

func compare(gold, actual []proposal) (matched, missing, extra int) {
	expected := make(map[string]int)
	for _, row := range gold {
		expected[identity(row)]++
	}
	for _, row := range actual {
		key := identity(row)
		if expected[key] > 0 {
			matched++
			expected[key]--
		} else {
			extra++
		}
	}
	return matched, len(gold) - matched, extra
}

type journal struct {
	imported map[string]int64
}

func (j *journal) importBatch(key string, rows []proposal, showReview bool) (created, reviewed int) {
	counts := make(map[string]int)
	for _, row := range rows {
		if len(row.Fields) > 0 {
			counts[row.Fields[0]]++
		}
	}
	for _, row := range rows {
		reason := "unknown row shape"
		if len(row.Fields) == 4 {
			id := row.Fields[0]
			amount, err := strconv.ParseInt(row.Fields[2], 10, 64)
			validAmount := err == nil && amount > 0
			switch {
			case counts[id] > 1:
				reason = "conflicting source rows"
			case !validAmount:
				reason = "price needs review"
			case row.Fields[3] != "RUB":
				reason = "unsupported currency in this import"
			default:
				key := key + "/" + id
				if _, exists := j.imported[key]; !exists {
					j.imported[key] = amount
					created++
				}
				continue
			}
		}
		reviewed++
		if showReview {
			fmt.Printf("review page=%d source=%q reason=%q\n", row.Page, strings.Join(row.Fields, " "), reason)
		}
	}
	return created, reviewed
}

func run(directory string) error {
	gold, err := load(directory, "truth")
	if err != nil {
		return err
	}
	var text []proposal
	for _, name := range []string{"text", "scan-text", "ocr", "vision-fixture"} {
		rows, err := load(directory, name)
		if err != nil {
			return err
		}
		if name == "text" {
			text = rows
		}
		matched, missing, extra := compare(gold, rows)
		fmt.Printf("%s: rows=%d matched=%d missing=%d extra=%d\n", name, len(rows), matched, missing, extra)
	}

	j := journal{imported: make(map[string]int64)}
	fmt.Println("layout-model=vision-fixture-v1 schema=proposal-v1")
	created, reviewed := j.importBatch("batch-17", text, true)
	var total int64
	for _, amount := range j.imported {
		total += amount
	}
	fmt.Printf("created=%d review=%d total-rub-minor=%d\n", created, reviewed, total)
	replay, _ := j.importBatch("batch-17", text, false)
	fmt.Printf("same key: created=%d journal=%d\n", replay, len(j.imported))
	if created != 2 || reviewed != 3 || replay != 0 {
		return errors.New("unexpected reconciliation")
	}
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai12 output-directory")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
