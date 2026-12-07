package main

import (
	"cmp"
	"fmt"
	"slices"
)

type source struct {
	revision int
	topic    int
	reader   string
	text     string
}

type reference struct {
	id       string
	revision int
}

type fragment struct {
	ref  reference
	text string
	vec  []int
}

type index struct {
	version int
	rows    []fragment
}

type question struct {
	reader string
	topic  int
}

type cacheKey struct {
	index int
	query question
}

type answer struct {
	text      string
	ref       reference
	fromCache bool
}

type library struct {
	sources map[string]source
	active  index
	cache   map[cacheKey]answer
}

type check struct {
	query question
	want  reference
}

func embedding(topic, version int) []int {
	v := make([]int, version+2)
	v[(topic+version)%3] = 1
	return v
}

func buildIndex(sources map[string]source, version int) index {
	target := index{
		version: version,
		rows:    make([]fragment, 0, len(sources)),
	}
	for id, doc := range sources {
		target.rows = append(target.rows, fragment{
			ref:  reference{id: id, revision: doc.revision},
			text: doc.text,
			vec:  embedding(doc.topic, version),
		})
	}
	slices.SortFunc(target.rows, func(a, b fragment) int {
		return cmp.Compare(a.ref.id, b.ref.id)
	})
	return target
}

func (l *library) permits(reader string, ref reference) bool {
	doc, exists := l.sources[ref.id]
	hasAccess := doc.reader == "" || doc.reader == reader
	return exists && doc.revision == ref.revision && hasAccess
}

func (l *library) find(target index, query question) (fragment, bool) {
	queryVector := embedding(query.topic, target.version)
	var best fragment
	var bestScore int
	for _, row := range target.rows {
		if !l.permits(query.reader, row.ref) {
			continue
		}
		var score int
		for i, value := range queryVector {
			score += value * row.vec[i]
		}
		if score > bestScore {
			best, bestScore = row, score
		}
	}
	return best, bestScore > 0
}

func (l *library) ask(query question) answer {
	key := cacheKey{index: l.active.version, query: query}
	if cached, ok := l.cache[key]; ok {
		if l.permits(query.reader, cached.ref) {
			cached.fromCache = true
			return cached
		}
		delete(l.cache, key)
	}
	row, ok := l.find(l.active, query)
	if !ok {
		return answer{text: "нет доступного источника"}
	}
	// The generator fixture returns the selected fragment verbatim.
	result := answer{text: row.text, ref: row.ref}
	l.cache[key] = result
	return result
}

func (l *library) evaluate(candidate index, cases []check) (int, error) {
	var passed int
	for _, test := range cases {
		got, _ := l.find(candidate, test.query)
		if got.ref != test.want {
			return passed, fmt.Errorf("evaluate index: got %+v, want %+v", got.ref, test.want)
		}
		passed++
	}
	return passed, nil
}

func (l *library) use(target index) {
	l.active = target
	clear(l.cache)
}
