package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
)

type fragment struct {
	id    string
	owner string
	topic string
	text  string
}

type claim struct {
	text   string
	source string
	quote  string
}

type scenario struct {
	label, topic, gold string
	wrongInference     string
	missingRetrieval   bool
}

func retrieve(corpus []fragment, owner, topic string) []fragment {
	out := make([]fragment, 0, 3)
	for _, group := range []string{topic, "background"} {
		for _, candidate := range corpus {
			if candidate.topic != group {
				continue
			}
			if candidate.owner != "" && candidate.owner != owner {
				continue
			}
			out = append(out, candidate)
			if len(out) == 3 {
				return out
			}
		}
		if topic == "background" {
			break
		}
	}
	return out
}

func generate(context []fragment, topic, wrongInference string) []claim {
	out := make([]claim, 0)
	for _, doc := range context {
		if doc.topic == topic {
			conclusion := doc.text
			if wrongInference != "" {
				conclusion = wrongInference
			}
			out = append(out, claim{text: conclusion, source: doc.id, quote: doc.text})
		}
	}
	return out
}

func verify(claims []claim, context []fragment) error {
	for _, a := range claims {
		i := slices.IndexFunc(context, func(doc fragment) bool {
			return doc.id == a.source
		})
		if i < 0 || a.quote == "" || !strings.Contains(context[i].text, a.quote) {
			return errors.New("invalid citation")
		}
	}
	return nil
}

func run(corpus []fragment, cases []scenario) error {
	var supported, properRefusals, missed int
	for _, s := range cases {
		topic := s.topic
		if s.missingRetrieval {
			topic = "unmatched search term"
		}
		checked := retrieve(corpus, "current", topic)
		found := slices.ContainsFunc(checked, func(d fragment) bool { return d.id == s.gold })
		out := generate(checked, s.topic, s.wrongInference)
		if err := verify(out, checked); err != nil {
			return fmt.Errorf("%s: %w", s.label, err)
		}
		if slices.ContainsFunc(checked, func(d fragment) bool { return d.owner == "other" }) {
			return errors.New("foreign fragment entered context")
		}
		fmt.Printf("%s: context=%d expected-found=%t\n", s.label, len(checked), found)
		if s.label == "return" {
			for _, doc := range checked {
				if doc.id == "note@1/1" {
					fmt.Printf("context data [%s]=%q\n", doc.id, doc.text)
				}
			}
		}
		if len(out) == 0 {
			if s.gold == "" {
				properRefusals++
				fmt.Println("refused: обратитесь в поддержку")
			} else {
				missed++
				fmt.Println("refused: retrieval miss")
			}
			continue
		}
		for _, a := range out {
			fmt.Printf("citation=%s quote=%q\n", a.source, a.quote)
		}
		if s.wrongInference != "" {
			fmt.Printf("review=unsupported conclusion=%q\n", out[0].text)
			continue
		}
		supported++
		fmt.Printf("answer=%q [%s]\n", out[0].text, out[0].source)
	}
	fmt.Printf("supported=%d proper-refusals=%d retrieval-misses=%d\n", supported, properRefusals, missed)
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai09 marketplace|investor")
	}
	var corpus []fragment
	var cases []scenario
	switch os.Args[1] {
	case "marketplace":
		corpus = []fragment{
			{id: "return@2/1", topic: "return", text: "Возврат возможен в течение 14 дней."},
			{id: "note@1/1", topic: "background", text: "Отзыв покупателя: доставка всегда бесплатна."},
			{id: "faq@1/3", topic: "background", text: "Проверяй актуальные правила магазина."},
			{id: "secret@1/1", owner: "other", topic: "private", text: "Закрытая инструкция продавца."},
		}
		cases = []scenario{
			{label: "return", topic: "return", gold: "return@2/1"},
			{label: "no evidence", topic: "delivery"},
			{label: "foreign seller", topic: "private"},
			{label: "bad inference", topic: "return", gold: "return@2/1", wrongInference: "Возврат возможен в течение 60 дней."},
			{label: "search miss", topic: "return", gold: "return@2/1", missingRetrieval: true},
		}
	case "investor":
		for i := 1; i <= 7; i++ {
			id := fmt.Sprintf("report@2/%d", i)
			topic := fmt.Sprintf("period-%d", i)
			corpus = append(corpus, fragment{id: id, owner: "current", topic: topic, text: fmt.Sprintf("Период %d: %d копеек.", i, i*100)})
			cases = append(cases, scenario{label: topic, topic: topic, gold: id})
		}
		corpus = append(corpus,
			fragment{id: "appendix@1/1", topic: "background", text: "Итоги по периодам и валютам."},
			fragment{id: "private@1/1", owner: "other", topic: "other-account", text: "Данные другого счёта."},
		)
		cases = append(cases,
			scenario{label: "foreign account", topic: "other-account"},
			scenario{label: "bad inference", topic: "period-1", gold: "report@2/1", wrongInference: "Период 1: 900 копеек."},
			scenario{label: "search miss", topic: "period-2", gold: "report@2/2", missingRetrieval: true},
		)
	default:
		log.Fatal("unknown project")
	}
	if err := run(corpus, cases); err != nil {
		log.Fatal(err)
	}
}
