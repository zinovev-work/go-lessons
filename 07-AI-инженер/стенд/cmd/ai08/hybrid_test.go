package main

import (
	"cmp"
	"slices"
	"testing"
)

// fuseRRF combines ranked candidate lists using Reciprocal Rank Fusion:
// score(id) = sum(1 / (k + rank)), where rank starts at 1.
func fuseRRF(k int, lists ...[]int) []int {
	scores := make(map[int]float64)
	for _, list := range lists {
		for idx, id := range list {
			scores[id] += 1.0 / float64(k+idx+1)
		}
	}
	ids := make([]int, 0, len(scores))
	for id := range scores {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b int) int {
		if d := cmp.Compare(scores[b], scores[a]); d != 0 {
			return d
		}
		return cmp.Compare(a, b)
	})
	return ids
}

func TestHybridRRFRecoversExactCodeMissedByVector(t *testing.T) {
	// Suppose document 42 has an exact SKU/ticker code missed by pure vector top-5.
	keywordTop := []int{42, 7, 15, 21, 30}
	vectorTop := []int{7, 15, 21, 30, 88}

	if slices.Contains(vectorTop, 42) {
		t.Fatal("fixture assumption broken: vector top-5 already contains exact code")
	}

	fused := fuseRRF(60, keywordTop, vectorTop)
	top5 := fused[:min(5, len(fused))]
	t.Logf("keyword=%v vector=%v rrf_top5=%v", keywordTop, vectorTop, top5)

	if !slices.Contains(top5, 42) {
		t.Fatalf("expected RRF top-5 to recover exact match 42, got %v", top5)
	}
	// Fragment 7 appears high in both lists, so RRF ranks it first.
	if top5[0] != 7 {
		t.Fatalf("expected shared top candidate 7 first, got %v", top5)
	}
}
