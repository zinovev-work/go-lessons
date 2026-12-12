package main

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestFindOverlapsAndFreshReviewer(t *testing.T) {
	overlaps := findOverlaps([]sliceTask{
		{ID: "w1", WriteFiles: []string{"routes.go", "a.go"}},
		{ID: "w2", WriteFiles: []string{"routes.go", "b.go"}},
	})
	if !slices.Equal(overlaps, []string{"routes.go(w1,w2)"}) {
		t.Fatalf("unexpected overlaps: %v", overlaps)
	}

	ok, _ := reviewerVerdict([]string{"a.go"}, []string{"a.go"}, true)
	if !ok {
		t.Fatal("expected clean diff to pass fresh reviewer")
	}
	bad, reason := reviewerVerdict([]string{"a.go"}, []string{"a.go", "migrations/001.sql"}, true)
	if bad || reason != "unexpected path migrations/001.sql" {
		t.Fatalf("expected unexpected path rejection, got bad=%t reason=%q", bad, reason)
	}
}

func TestWorktreeLifecycleRunsCleanly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tasks := []sliceTask{
		{ID: "w1", Branch: "feat/one", WriteFiles: []string{"one.go"}},
		{ID: "w2", Branch: "feat/two", WriteFiles: []string{"two.go"}},
	}
	if err := demoWorktrees(ctx, "test", tasks); err != nil {
		t.Fatalf("demoWorktrees failed: %v", err)
	}
}
