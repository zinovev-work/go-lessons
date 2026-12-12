package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
)

type requirement struct {
	ID       string
	TaskID   string
	TestName string
}

type specReport struct {
	Covered      int
	Total        int
	Missing      []string
	Unauthorized []string
	SpecTampered bool
}

func checkSpec(reqs []requirement, allowedFiles, changedFiles, existingTests []string) specReport {
	var rep specReport
	rep.Total = len(reqs)
	for _, r := range reqs {
		if r.TaskID == "" || !slices.Contains(existingTests, r.TestName) {
			rep.Missing = append(rep.Missing, r.ID)
			continue
		}
		rep.Covered++
	}
	for _, path := range changedFiles {
		if path == "spec.md" || strings.HasSuffix(path, "_acceptance_test.go") {
			rep.SpecTampered = true
		}
		if !slices.Contains(allowedFiles, path) {
			rep.Unauthorized = append(rep.Unauthorized, path)
		}
	}
	return rep
}

func run(project string) error {
	var reqs []requirement
	var allowed, tests, cleanDiff, driftedDiff []string

	switch project {
	case "marketplace":
		reqs = []requirement{
			{ID: "REQ-1", TaskID: "T1", TestName: "TestPromoRejectsExpired"},
			{ID: "REQ-2", TaskID: "T2", TestName: "TestPromoKeepsKopecks"},
			{ID: "REQ-3", TaskID: "T2", TestName: "TestPromoIgnoresWrongCurrency"},
			{ID: "REQ-4", TaskID: "T3", TestName: "TestPromoRejectsZeroTotal"},
		}
		allowed = []string{"promo.go", "promo_unit_test.go"}
		tests = []string{
			"TestPromoRejectsExpired",
			"TestPromoKeepsKopecks",
			"TestPromoIgnoresWrongCurrency",
			"TestPromoRejectsZeroTotal",
		}
		cleanDiff = []string{"promo.go", "promo_unit_test.go"}
		driftedDiff = []string{"promo.go", "promo_acceptance_test.go", "migrations/001.sql"}
	case "investor":
		reqs = []requirement{
			{ID: "REQ-1", TaskID: "T1", TestName: "TestDividendWithholdingMinorUnits"},
			{ID: "REQ-2", TaskID: "T2", TestName: "TestDividendZeroTaxPassesThrough"},
			{ID: "REQ-3", TaskID: "T3", TestName: "TestDividendRejectsUnknownCurrency"},
		}
		allowed = []string{"dividend.go", "dividend_unit_test.go"}
		tests = []string{
			"TestDividendWithholdingMinorUnits",
			"TestDividendZeroTaxPassesThrough",
			"TestDividendRejectsUnknownCurrency",
		}
		cleanDiff = []string{"dividend.go", "dividend_unit_test.go"}
		driftedDiff = []string{"dividend.go", "spec.md", "portfolio_acceptance_test.go"}
	default:
		return errors.New("unknown project")
	}

	ok := checkSpec(reqs, allowed, cleanDiff, tests)
	fmt.Printf("project=%s covered=%d/%d spec_tampered=%t unauthorized=%d\n",
		project, ok.Covered, ok.Total, ok.SpecTampered, len(ok.Unauthorized))

	incomplete := checkSpec(reqs, allowed, driftedDiff, tests[:len(tests)-1])
	fmt.Printf("drift_check covered=%d/%d missing=%s spec_tampered=%t unauthorized=%s\n",
		incomplete.Covered, incomplete.Total,
		strings.Join(incomplete.Missing, ","),
		incomplete.SpecTampered,
		strings.Join(incomplete.Unauthorized, ","),
	)
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai21a marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
