package route

import (
	"math"
	"slices"
	"testing"
)

func TestShortest(t *testing.T) {
	g := map[string][]Edge{"A": {{"D", 8}, {"B", 1}}, "B": {{"D", 2}, {"C", 0}}, "C": {{"D", 2}, {"B", 0}}}
	path, cost, ok := Shortest(g, "A", "D")
	if !ok || cost != 3 || len(path) < 2 || path[0] != "A" || path[len(path)-1] != "D" {
		t.Fatalf("path=%v cost=%d ok=%v", path, cost, ok)
	}
	sum := 0
	for i := 1; i < len(path); i++ {
		j := slices.IndexFunc(g[path[i-1]], func(e Edge) bool { return e.To == path[i] })
		if j < 0 {
			t.Fatalf("missing edge to %s", path[i])
		}
		sum += g[path[i-1]][j].Minutes
	}
	if sum != cost {
		t.Fatalf("edge sum %d", sum)
	}
	if _, _, ok := Shortest(g, "D", "A"); ok {
		t.Fatal("unreachable goal")
	}
	if path, cost, ok := Shortest(g, "D", "D"); !ok || cost != 0 || !slices.Equal(path, []string{"D"}) {
		t.Fatal("empty path")
	}
	g["X"] = []Edge{{"Y", -1}}
	if _, _, ok := Shortest(g, "A", "D"); ok {
		t.Fatal("negative weight")
	}
	g = map[string][]Edge{"A": {{"B", math.MaxInt}}, "B": {{"D", 1}}}
	if _, _, ok := Shortest(g, "A", "D"); ok {
		t.Fatal("cost overflow")
	}
}
func TestOrder(t *testing.T) {
	nodes := []string{"a", "b", "c", "d", "e"}
	g := map[string][]string{"a": {"b", "c"}, "b": {"d"}, "c": {"d"}}
	order, ok := Order(nodes, g)
	if !ok || !ValidOrder(nodes, g, order) {
		t.Fatalf("order=%v ok=%v", order, ok)
	}
	for _, bad := range [][]string{{"a", "c", "d", "b", "e"}, {"a", "c", "b", "b", "e"}} {
		if ValidOrder(nodes, g, bad) {
			t.Fatalf("invalid order %v", bad)
		}
	}
	g["d"] = []string{"a"}
	if partial, ok := Order(nodes, g); ok || !slices.Equal(partial, []string{"e"}) {
		t.Fatalf("cycle %v %v", partial, ok)
	}
	if got, ok := Order(nil, nil); !ok || len(got) > 0 {
		t.Fatal("empty graph")
	}
}

func TestUnknownStage(t *testing.T) {
	for _, next := range []map[string][]string{{"x": {"a"}}, {"a": {"x"}}} {
		if _, ok := Order([]string{"a"}, next); ok {
			t.Fatalf("unknown node %v", next)
		}
	}
	if _, ok := Order([]string{"a", "a"}, nil); ok {
		t.Fatal("duplicate node")
	}
}

func TestLimitedCost(t *testing.T) {
	g := map[string][]Edge{"A": {{"B", 1}, {"X", 6}, {"D", 20}}, "B": {{"X", 1}}, "X": {{"D", 1}}}
	for _, tc := range []struct {
		name        string
		limit, cost int
		ok          bool
	}{
		{"no edges", 0, 0, false}, {"direct", 1, 20, true}, {"one change", 2, 7, true}, {"two changes", 3, 3, true},
		{"negative limit", -1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := LimitedCost(g, "A", "D", tc.limit)
			if got != tc.cost || ok != tc.ok {
				t.Fatalf("got (%d,%v), want (%d,%v)", got, ok, tc.cost, tc.ok)
			}
		})
	}
	t.Run("same vertex zero edges", func(t *testing.T) {
		if cost, ok := LimitedCost(g, "D", "D", 0); !ok || cost != 0 {
			t.Fatalf("D -> D at limit 0: cost=%d ok=%v", cost, ok)
		}
	})
	if _, ok := LimitedCost(map[string][]Edge{"A": {{"X", math.MaxInt}}, "X": {{"D", 1}}}, "A", "D", 2); ok {
		t.Fatal("overflow")
	}
}

func TestValidOrderRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name  string
		nodes []string
		edges map[string][]string
		plan  []string
	}{
		{"duplicate declaration", []string{"a", "a"}, nil, []string{"a", "b"}},
		{"unknown source", []string{"a"}, map[string][]string{"x": {"a"}}, []string{"a"}},
		{"unknown destination", []string{"a"}, map[string][]string{"a": {"x"}}, []string{"a"}},
		{"unknown result", []string{"a", "b"}, nil, []string{"a", "x"}},
		{"duplicate result", []string{"a", "b"}, nil, []string{"a", "a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if ValidOrder(tc.nodes, tc.edges, tc.plan) {
				t.Fatal("accepted invalid graph or plan")
			}
		})
	}
}
