package main

import (
	"slices"
	"testing"
)

func TestCheckSpecDetectsMissingCoverageAndTampering(t *testing.T) {
	reqs := []requirement{
		{ID: "REQ-1", TaskID: "T1", TestName: "TestOne"},
		{ID: "REQ-2", TaskID: "T2", TestName: "TestTwo"},
	}
	allowed := []string{"feature.go"}
	changed := []string{"feature.go", "spec.md", "extra.go"}
	tests := []string{"TestOne"}

	rep := checkSpec(reqs, allowed, changed, tests)
	if rep.Covered != 1 || rep.Total != 2 {
		t.Fatalf("expected 1/2 covered, got %d/%d", rep.Covered, rep.Total)
	}
	if !slices.Equal(rep.Missing, []string{"REQ-2"}) {
		t.Fatalf("expected REQ-2 missing, got %v", rep.Missing)
	}
	if !rep.SpecTampered {
		t.Fatal("expected SpecTampered=true when spec.md changed in implementation diff")
	}
	if !slices.Contains(rep.Unauthorized, "extra.go") {
		t.Fatalf("expected extra.go in unauthorized paths, got %v", rep.Unauthorized)
	}
}
