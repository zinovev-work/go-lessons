package main

import (
	"fmt"
	"log"
	"maps"
	"os"
)

type scenario struct {
	sources  map[string]source
	revised  string
	reader   string
	reviewer string
}

var scenarios = map[string]scenario{
	"marketplace": {
		sources: map[string]source{
			"policy":  {revision: 1, topic: 0, text: "возврат в течение 30 дней"},
			"old-faq": {revision: 1, topic: 1, text: "архивная памятка"},
			"seller":  {revision: 1, topic: 2, reader: "seller-a", text: "инструкция продавца"},
		},
		revised:  "возврат в течение 14 дней",
		reader:   "seller-a",
		reviewer: "support",
	},
	"investor": {
		sources: map[string]source{
			"policy":  {revision: 1, topic: 0, text: "комиссия 200 копеек"},
			"old-faq": {revision: 1, topic: 1, text: "архивный отчёт"},
			"seller":  {revision: 1, topic: 2, reader: "account-a", text: "отчёт счёта А"},
		},
		revised:  "комиссия 175 копеек",
		reader:   "account-a",
		reviewer: "auditor",
	},
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: knowledge marketplace|investor")
	}
	data, ok := scenarios[os.Args[1]]
	if !ok {
		log.Fatal("unknown scenario")
	}
	if err := run(data); err != nil {
		log.Fatal(err)
	}
}

func run(data scenario) error {
	sources := maps.Clone(data.sources)
	old := buildIndex(sources, 1)
	l := library{sources: sources, active: old, cache: make(map[cacheKey]answer)}

	public := question{reader: data.reader, topic: 0}
	archive := question{reader: data.reader, topic: 1}
	private := question{reader: data.reader, topic: 2}
	review := question{reader: data.reviewer, topic: 2}
	if result := l.ask(review); result.ref.id != "" {
		return fmt.Errorf("reviewer received reference before grant: %+v", result.ref)
	}

	show("до изменения", l.ask(public))
	show("до удаления", l.ask(archive))
	show("до отзыва", l.ask(private))
	show("из кэша", l.ask(private))

	doc := l.sources["policy"]
	doc.revision++
	doc.text = data.revised
	l.sources["policy"] = doc
	delete(l.sources, "old-faq")
	doc = l.sources["seller"]
	doc.reader = data.reviewer
	l.sources["seller"] = doc

	fmt.Printf("индекс v1 ещё хранит %d фрагмента\n", len(old.rows))
	show("после изменения", l.ask(public))
	show("после удаления", l.ask(archive))
	show("после отзыва", l.ask(private))
	show("с новым доступом", l.ask(review))

	replacement := buildIndex(l.sources, 2)
	cases := []check{
		{query: public, want: reference{id: "policy", revision: 2}},
		{query: archive},
		{query: private},
		{query: review, want: reference{id: "seller", revision: 1}},
	}
	passed, err := l.evaluate(replacement, cases)
	if err != nil {
		return err
	}
	fmt.Printf("кандидат v2: %d/%d, размерность %d → %d\n",
		passed,
		len(cases),
		len(old.rows[0].vec),
		len(replacement.rows[0].vec),
	)
	l.use(replacement)
	show("после переключения", l.ask(public))
	show("удалённый документ", l.ask(archive))
	show("старый доступ", l.ask(private))

	l.use(old)
	show("откат, старые правила", l.ask(public))
	show("откат, удалённый документ", l.ask(archive))
	show("откат, старый доступ", l.ask(private))
	return nil
}

func show(label string, a answer) {
	if a.ref.id == "" {
		fmt.Printf("%s: %s\n", label, a.text)
		return
	}
	fmt.Printf("%s: %s [%s@%d, cache=%t]\n", label, a.text, a.ref.id, a.ref.revision, a.fromCache)
}
