package main

import (
	"context"
	"strings"
	"testing"
)

func TestWorkflowPatternsRespectGatesAndLimits(t *testing.T) {
	ctx := context.Background()
	sim := &scriptedRunner{
		replies: map[string][]string{
			"router":    {"unknown-lane"},
			"extract":   {"amount=0"},
			"generator": {"bad1", "bad2"},
			"critic":    {"fix1", "fix2"},
		},
	}

	lane, err := routeRequest(ctx, sim, []string{"refund", "delivery"}, "?")
	if err != nil || lane != "manual" {
		t.Fatalf("expected manual fallback lane, got %q err=%v", lane, err)
	}

	_, err = runChainWithGate(ctx, sim, "bad", func(s string) bool { return strings.Contains(s, "amount=12500") })
	if err == nil {
		t.Fatal("expected chain gate to stop step 2")
	}

	_, rounds, err := refineLoop(ctx, sim, "seed", 2, func(s string) string { return "still wrong" })
	if err == nil || rounds != 2 {
		t.Fatalf("expected evaluator limit error at round 2, got rounds=%d err=%v", rounds, err)
	}
}

func TestFanOutRespectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sim := &scriptedRunner{replies: map[string][]string{}}
	_, _, err := fanOutSections(ctx, sim, []string{"a", "b", "c"}, 1)
	if err == nil {
		t.Fatal("expected canceled context error")
	}
}
