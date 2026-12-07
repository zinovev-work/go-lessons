package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"time"

	"example.com/go-lessons/ai/model"
)

//go:embed schema.json
var priceSchema json.RawMessage

// categories lists the labels the application accepts before choosing a queue.
var categories = []string{"delivery", "refund", "quality", "unknown"}

type sample struct {
	name    string
	replies []string
	want    string
}

type ticket struct {
	text    string
	replies []string
	want    string
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai03 marketplace|investor|tickets")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func run(project string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cutoff := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	const validPrice = `{"sku":"M-17","price_kopecks":12500,"currency":"RUB","date":"2026-12-06"}`
	const validOperation = `{"code":"ACME","amount_kopecks":4600,"currency":"RUB","date":"2026-12-06"}`
	var input model.Input
	var cases []sample
	var validate func(string) error

	switch project {
	case "tickets":
		return classify(ctx)
	case "marketplace":
		input = model.Input{
			Text:        "M-17, цена 125 рублей, дата 2026-12-06",
			Instruction: "Извлеки цену в копейках. Используй только исходные данные.",
		}
		format, err := json.Marshal(map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name": "price", "strict": true, "schema": priceSchema,
			},
		})
		if err != nil {
			return fmt.Errorf("encode price schema: %w", err)
		}
		input.Format = format
		validate = func(raw string) error { return validatePrice(raw, "M-17", cutoff) }
		cases = []sample{
			{name: "valid", replies: []string{validPrice}, want: "accepted"},
			{name: "extra field", replies: []string{`{"sku":"M-17","price_kopecks":12500,"currency":"RUB","date":"2026-12-06","note":"extra"}`}, want: "unknown field"},
			{name: "fractional", replies: []string{`{"sku":"M-17","price_kopecks":125.50,"currency":"RUB","date":"2026-12-06"}`}, want: "invalid field type"},
			{name: "invented sku", replies: []string{`{"sku":"X-99","price_kopecks":12500,"currency":"RUB","date":"2026-12-06"}`}, want: "unexpected sku"},
			{name: "syntax retry", replies: []string{`{"sku":`, validPrice}, want: "accepted"},
			{name: "syntax exhausted", replies: []string{`{`, `[`}, want: "invalid json"},
		}
	case "investor":
		input = model.Input{Text: "ACME, поступление 46 рублей, 2026-12-06"}
		validate = func(raw string) error { return validateOperation(raw, "ACME", cutoff) }
		cases = []sample{
			{name: "valid", replies: []string{validOperation}, want: "accepted"},
			{name: "negative receipt", replies: []string{`{"code":"ACME","amount_kopecks":-4600,"currency":"RUB","date":"2026-12-06"}`}, want: "expected positive minor-unit amount"},
			{name: "extra field", replies: []string{`{"code":"ACME","amount_kopecks":4600,"currency":"RUB","date":"2026-12-06","actions":[]}`}, want: "unknown field"},
			{name: "duplicate amount", replies: []string{`{"code":"ACME","amount_kopecks":4600,"amount_kopecks":9,"currency":"RUB","date":"2026-12-06"}`}, want: "duplicate field"},
			{name: "syntax retry", replies: []string{`{`, validOperation}, want: "accepted"},
		}
	default:
		return errors.New("unknown project")
	}
	for _, entry := range cases {
		if err := check(ctx, input, entry, validate); err != nil {
			return err
		}
	}
	return nil
}

func check(ctx context.Context, input model.Input, entry sample, validate func(string) error) error {
	replies := make([]model.Reply, 0, len(entry.replies))
	for _, raw := range entry.replies {
		replies = append(replies, model.Reply{Text: raw, Model: "fixture-v1", Finish: "stop"})
	}
	server := model.Simulator(replies)
	defer server.Close()
	client := model.Client{Endpoint: server.URL, HTTP: server.Client(), Model: "fixture-v1"}
	attempts, err := generate(ctx, client, input, validate)
	status := "accepted"
	if err != nil {
		status = err.Error()
	}
	fmt.Printf("%s: %s; attempts=%d\n", entry.name, status, attempts)
	if status != entry.want || attempts != len(entry.replies) {
		return fmt.Errorf("unexpected result for %s", entry.name)
	}
	return nil
}

func generate(ctx context.Context, client model.Generator, input model.Input, validate func(string) error) (int, error) {
	for attempt := 1; attempt <= 2; attempt++ {
		reply, err := client.Generate(ctx, input)
		if err != nil {
			return attempt, err
		}
		if reply.Finish != "stop" {
			return attempt, fmt.Errorf("unusable finish: %s", reply.Finish)
		}
		err = validate(reply.Text)
		if !errors.Is(err, errJSON) || attempt == 2 {
			return attempt, err
		}
	}
	return 2, errJSON
}

func classify(ctx context.Context) error {
	const instruction = "Отнеси обращение к одной категории: delivery, refund, quality или unknown."
	cases := []ticket{
		{text: "Курьер не привёз заказ", replies: []string{`{"category":"delivery"}`}, want: "route=delivery"},
		{text: "Хочу вернуть оплату", replies: []string{`{"category":"refund"}`}, want: "route=refund"},
		{text: "Товар пришёл с трещиной", replies: []string{`{"category":"quality"}`}, want: "route=quality"},
		{text: "Разберитесь, пожалуйста", replies: []string{`{"category":"unknown"}`}, want: "route=manual reason=unknown category"},
		{text: "Где мой заказ?", replies: []string{`{"category":"shipping"}`}, want: "route=manual reason=label outside list"},
		{text: "Где мой заказ?", replies: []string{`{"category":`, `{"category":"delivery"}`}, want: "route=delivery attempts=2"},
		{text: "Где мой заказ?", replies: []string{`{"category":"delivery","note":"extra"}`}, want: "route=manual reason=unknown field"},
	}
	for _, t := range cases {
		replies := make([]model.Reply, 0, len(t.replies))
		for _, raw := range t.replies {
			replies = append(replies, model.Reply{Text: raw, Model: "fixture-v1", Finish: "stop"})
		}
		server := model.Simulator(replies)
		client := model.Client{Endpoint: server.URL, HTTP: server.Client(), Model: "fixture-v1"}
		attempts, route, reason := routeTicket(ctx, client, model.Input{Instruction: instruction, Text: t.text})
		server.Close()
		got := "route=" + route
		if reason != "" {
			got += " reason=" + reason
		}
		if attempts > 1 {
			got += fmt.Sprintf(" attempts=%d", attempts)
		}
		fmt.Printf("%s: %s\n", t.text, got)
		if got != t.want {
			return fmt.Errorf("unexpected result for %q", t.text)
		}
	}
	return nil
}

// routeTicket keeps the bounded retry for broken JSON and returns the queue
// together with the reason of a manual route.
func routeTicket(ctx context.Context, client model.Generator, input model.Input) (int, string, string) {
	for attempt := 1; attempt <= 2; attempt++ {
		reply, err := client.Generate(ctx, input)
		if err != nil || reply.Finish != "stop" {
			return attempt, "manual", "no reply"
		}
		queue, err := validateCategory(reply.Text)
		if !errors.Is(err, errJSON) || attempt == 2 {
			if err != nil {
				return attempt, "manual", err.Error()
			}
			if queue == "manual" {
				return attempt, queue, "unknown category"
			}
			return attempt, queue, ""
		}
	}
	return 2, "manual", errJSON.Error()
}

func validateCategory(raw string) (string, error) {
	var c struct {
		Category string `json:"category"`
	}
	if err := exactObject(raw, &c, "category"); err != nil {
		return "", err
	}
	if !slices.Contains(categories, c.Category) {
		return "", errors.New("label outside list")
	}
	if c.Category == "unknown" {
		return "manual", nil
	}
	return c.Category, nil
}
