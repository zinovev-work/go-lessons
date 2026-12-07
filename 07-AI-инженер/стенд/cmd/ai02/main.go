package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"example.com/go-lessons/ai/model"
)

type example struct {
	input string
	texts [3]string
}

var projects = map[string]example{
	"marketplace": {
		input: "В правилах возврата указан срок 14 дней. Кратко поясни срок.",
		texts: [3]string{"Вернуть можно в течение 14 дней.", "Срок возврата — 14 дней.", "Правила дают 14 дней на возврат."},
	},
	"investor": {
		input: "Период ноябрь. В отчёте 3 операции, итог 45000 копеек. Кратко поясни итог.",
		texts: [3]string{"В ноябре 3 операции на 45000 копеек.", "Итог трёх операций — 45000 копеек.", "Отчёт за ноябрь: 3 операции, 45000 копеек."},
	},
}

func main() {
	log.SetFlags(0)
	realAPI := flag.Bool("real", false, "use OpenAI Chat Completions")
	inputRate := flag.Float64("input-rate", 2, "dollars per million input tokens")
	outputRate := flag.Float64("output-rate", 8, "dollars per million output tokens")
	flag.Parse()
	sample, ok := projects[flag.Arg(0)]
	if !ok || flag.NArg() != 1 {
		log.Fatal("usage: ai02 [flags] marketplace|investor")
	}

	client := model.Client{HTTP: &http.Client{Timeout: 30 * time.Second}}
	date := "fixture"
	if *realAPI {
		client.Model = os.Getenv("MODEL_NAME")
		client.Key = os.Getenv("OPENAI_API_KEY")
		if client.Model == "" || client.Key == "" {
			log.Fatal("set model_name and openai_api_key")
		}
		client.Endpoint = "https://api.openai.com/v1/chat/completions"
		date = time.Now().UTC().Format(time.DateOnly)
	} else {
		replies := make([]model.Reply, 0, len(sample.texts))
		for i, text := range sample.texts {
			replies = append(replies, model.Reply{
				Text: text, Model: "fixture-v1", Finish: "stop",
				Usage: model.Usage{InputTokens: 30, OutputTokens: 10 + i*2},
			})
		}
		server := model.Simulator(replies)
		defer server.Close()
		client.Endpoint, client.Model = server.URL, "fixture-v1"
	}

	if err := run(context.Background(), client, sample.input, date, *inputRate, *outputRate); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, generator model.Generator, input, date string, inRate, outRate float64) error {
	var total float64
	for i := 1; i <= 3; i++ {
		out, err := generator.Generate(ctx, model.Input{Text: input})
		if err != nil {
			return fmt.Errorf("attempt %d: %w", i, err)
		}
		total += model.CostUSD(out.Usage, inRate, outRate)
		fmt.Printf("%d %s %s %s %d/%d %q\n",
			i, date, out.Model, out.Finish, out.Usage.InputTokens, out.Usage.OutputTokens, out.Text)
	}
	fmt.Printf("estimated usd/1000=%.3f\n", total*1000/3)
	return nil
}
