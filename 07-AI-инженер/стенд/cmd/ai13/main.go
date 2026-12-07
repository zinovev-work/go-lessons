package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"example.com/go-lessons/ai/model"
)

type event struct {
	outcome string
	index   string
	source  string
}

type scenario struct {
	name   string
	events []event
}

type vote struct {
	answer, user, value, reason string
}

type voter struct{ answer, user string }

type timings struct {
	first time.Duration
	total time.Duration
}

func answerID(scenario string, number int) string {
	return fmt.Sprintf("%s-%02d", scenario, number)
}

// revision splits "doc@rev/chunk" into the document and its revision number.
func revision(source string) (string, int) {
	doc, rest, ok := strings.Cut(source, "@")
	if !ok {
		return "", 0
	}
	number, _, _ := strings.Cut(rest, "/")
	rev, err := strconv.Atoi(number)
	if err != nil {
		return "", 0
	}
	return doc, rev
}

func fixture(ctx context.Context) (timings, error) {
	start := time.Now()
	wait := time.NewTimer(2 * time.Millisecond)
	defer wait.Stop()
	select {
	case <-ctx.Done():
		return timings{}, ctx.Err()
	case <-wait.C:
	}
	first := time.Since(start)
	wait.Reset(3 * time.Millisecond)
	select {
	case <-ctx.Done():
		return timings{}, ctx.Err()
	case <-wait.C:
	}
	return timings{first: first, total: time.Since(start)}, nil
}

func scenarioFor(project string) (scenario, error) {
	switch project {
	case "marketplace":
		return scenario{name: "seller", events: []event{
			{outcome: "ok", index: "i2", source: "return@2/1"},
			{outcome: "refused", index: "i2"},
			{outcome: "wrong_answer", index: "i1", source: "return@1/1"},
			{outcome: "invalid_schema", index: "i2", source: "faq@2/3"},
			{outcome: "refused", index: "i2"},
		}}, nil
	case "investor":
		return scenario{name: "broker", events: []event{
			{outcome: "ok", index: "i2", source: "report@2/1"},
			{outcome: "ok", index: "i2", source: "report@2/2"},
			{outcome: "wrong_answer", index: "i2", source: "report@2/1"},
			{outcome: "invalid_schema", index: "i2", source: "report@2/2"},
			{outcome: "refused", index: "i2"},
		}}, nil
	default:
		return scenario{}, errors.New("unknown project")
	}
}

func run(project string) error {
	if project == "feedback" {
		return feedback()
	}
	s, err := scenarioFor(project)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var counts = make(map[string]int)
	usage := model.Usage{InputTokens: 30, OutputTokens: 12}
	cost := model.CostUSD(usage, 2, 8)
	notes := make([]string, 0, len(s.events))
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey || a.Key == slog.LevelKey {
				return slog.Attr{}
			}
			return a
		},
	}))

	for i, e := range s.events {
		timing, err := fixture(ctx)
		if err != nil {
			return fmt.Errorf("generation %d: %w", i+1, err)
		}
		counts[e.outcome]++
		traceID := answerID(s.name, i+1)
		logger.Info("generation",
			"trace", traceID,
			"question_ref", fmt.Sprintf("q-%02d", i+1),
			"fixture", "clock-v1",
			"model", "fixture-v1",
			"prompt", "p2",
			"index", e.index,
			"source", e.source,
			"outcome", e.outcome,
			"in_tokens", usage.InputTokens,
			"out_tokens", usage.OutputTokens,
			"first_us", timing.first.Microseconds(),
			"total_us", timing.total.Microseconds(),
		)
		if e.outcome == "wrong_answer" {
			reason := "generation"
			if e.index != "i2" {
				reason = "stale retrieval"
			}
			notes = append(notes, fmt.Sprintf("trace=%s index=%s source=%s diagnosis=%q", traceID, e.index, e.source, reason))
		}
	}
	for _, note := range notes {
		fmt.Println(note)
	}
	rate := float64(counts["refused"]) / float64(len(s.events))
	fmt.Printf("refusals=%d/%d malformed=%d/%d content-errors=%d cost-usd=%.6f\n",
		counts["refused"],
		len(s.events),
		counts["invalid_schema"],
		len(s.events),
		counts["wrong_answer"],
		float64(len(s.events))*cost,
	)
	invariantOutcomes := []string{"ok", "wrong_answer", "invalid_schema", "refused"}
	fmt.Printf("outcome-labels=%d alert=%t\n", len(invariantOutcomes), rate > 0.3)
	return nil
}

// feedback applies explicit user votes to the answers of one marketplace run.
// One user keeps a single vote per answer: a later vote replaces the earlier one.
func feedback() error {
	s, err := scenarioFor("marketplace")
	if err != nil {
		return err
	}
	answers := make(map[string]event, len(s.events))
	refs := make(map[string]string, len(s.events))
	current := make(map[string]int)
	for i, e := range s.events {
		id := answerID(s.name, i+1)
		answers[id] = e
		refs[id] = fmt.Sprintf("q-%02d", i+1)
		if doc, rev := revision(e.source); doc != "" && rev > current[doc] {
			current[doc] = rev
		}
	}
	votes := []vote{
		{answer: "seller-03", user: "u-7", value: "up"},
		{answer: "seller-03", user: "u-7", value: "down", reason: "Взял старую редакцию"},
		{answer: "seller-01", user: "u-9", value: "up"},
		{answer: "seller-09", user: "u-7", value: "up"},
	}
	latest := make(map[voter]vote)
	for _, v := range votes {
		if _, known := answers[v.answer]; !known {
			fmt.Printf("feedback answer=%s rejected=unknown answer\n", v.answer)
			continue
		}
		key := voter{answer: v.answer, user: v.user}
		if previous, seen := latest[key]; seen {
			fmt.Printf("feedback answer=%s user=%s vote=%s reason=%q replaced=%s\n",
				v.answer, v.user, v.value, v.reason, previous.value)
		} else {
			fmt.Printf("feedback answer=%s user=%s vote=%s\n", v.answer, v.user, v.value)
		}
		latest[key] = v
	}
	tally := make(map[string]*[2]int)
	var rated []string
	for key, v := range latest {
		if _, done := tally[key.answer]; !done {
			tally[key.answer] = new([2]int)
			rated = append(rated, key.answer)
		}
		if v.value == "up" {
			tally[key.answer][0]++
		} else {
			tally[key.answer][1]++
		}
	}
	slices.Sort(rated)
	for _, answer := range rated {
		fmt.Printf("votes %s up=%d down=%d\n", answer, tally[answer][0], tally[answer][1])
	}
	fmt.Printf("responded=%d/%d\n", len(rated), len(answers))
	for _, answer := range rated {
		e := answers[answer]
		doc, rev := revision(e.source)
		stale := doc != "" && current[doc] > rev
		if tally[answer][1] == 0 {
			continue
		}
		fmt.Printf("trace %s index=%s prompt=p2 source=%s current=%d stale=%t\n",
			answer, e.index, e.source, current[doc], stale)
		if stale {
			fmt.Printf("regression candidate=%s anonymized=true\n", refs[answer])
		}
	}
	if len(rated) != 2 || tally["seller-03"][1] != 1 || tally["seller-03"][0] != 0 {
		return errors.New("unexpected vote tally")
	}
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 || !slices.Contains([]string{"marketplace", "investor", "feedback"}, os.Args[1]) {
		log.Fatal("usage: ai13 marketplace|investor|feedback")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
