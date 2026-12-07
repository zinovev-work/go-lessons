package main

import "testing"

func TestAskRevalidatesSource(t *testing.T) {
	tests := []struct {
		name   string
		change func(map[string]source)
	}{
		{name: "new revision", change: func(sources map[string]source) {
			doc := sources["doc"]
			doc.revision++
			sources["doc"] = doc
		}},
		{name: "deleted source", change: func(sources map[string]source) {
			delete(sources, "doc")
		}},
		{name: "revoked reader", change: func(sources map[string]source) {
			doc := sources["doc"]
			doc.reader = "reviewer"
			sources["doc"] = doc
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sources := map[string]source{
				"doc": {revision: 1, reader: "owner", text: "document v1"},
			}
			l := library{
				sources: sources,
				active:  buildIndex(sources, 1),
				cache:   make(map[cacheKey]answer),
			}
			query := question{reader: "owner"}
			if got := l.ask(query); got.ref.id != "doc" {
				t.Fatalf("initial answer: %+v", got)
			}
			if got := l.ask(query); !got.fromCache {
				t.Fatalf("cache was not exercised: %+v", got)
			}
			tc.change(sources)
			if got := l.ask(query); got.ref.id != "" || got.fromCache {
				t.Fatalf("answer after source change: %+v", got)
			}
		})
	}
}

func TestEvaluateRejectsStaleIndex(t *testing.T) {
	t.Parallel()
	sources := map[string]source{
		"doc": {revision: 1, text: "document v1"},
	}
	stale := buildIndex(sources, 2)
	sources["doc"] = source{revision: 2, text: "document v2"}
	l := library{sources: sources}
	cases := []check{
		{query: question{reader: "owner"}, want: reference{id: "doc", revision: 2}},
	}

	if _, err := l.evaluate(stale, cases); err == nil {
		t.Fatal("stale candidate was accepted")
	}
	if passed, err := l.evaluate(buildIndex(sources, 2), cases); err != nil || passed != len(cases) {
		t.Fatalf("caught-up candidate: passed %d, error %v", passed, err)
	}
}
