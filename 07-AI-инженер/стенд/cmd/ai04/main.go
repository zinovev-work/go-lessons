package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"

	"example.com/go-lessons/ai/model"
)

func main() {
	log.SetFlags(0)
	browser := flag.Bool("serve", false, "serve a local SSE page")
	flag.Parse()
	budget := 3 * time.Second
	words := [2]string{"Возврат", "в течение 14 дней"}
	switch flag.Arg(0) {
	case "marketplace":
	case "investor":
		budget = 2 * time.Second
		words = [2]string{"Ноябрь", "3 операции на 45000 копеек"}
	default:
		log.Fatal("usage: ai04 [-serve] marketplace|investor")
	}
	if *browser {
		log.Fatal(serve(budget, words))
	}
	if err := run(budget, words); err != nil {
		log.Fatal(err)
	}
}

func run(budget time.Duration, words [2]string) error {
	fmt.Printf("budget=%s delay=5s\n", budget)
	if err := checkTimeout(budget); err != nil {
		return err
	}
	if err := checkRetry(budget); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	result := make(chan string, 2)
	server := httptest.NewServer(stream(budget, words, func(status string) { result <- status }))
	defer server.Close()
	if err := readStream(ctx, server.Client(), server.URL, false); err != nil {
		return err
	}
	if err := readStream(ctx, server.Client(), server.URL, true); err != nil {
		return err
	}
	for _, want := range []string{"complete", "stopped"} {
		select {
		case got := <-result:
			if got != want {
				return fmt.Errorf("stream outcome %q, want %q", got, want)
			}
			fmt.Println("generation=" + got)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func checkTimeout(budget time.Duration) error {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := pause(r.Context(), 5*time.Second); err == nil {
			model.ReplyJSON(w, model.Reply{Model: "fixture", Finish: "stop", Text: "late"})
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	g := model.Client{Endpoint: server.URL, HTTP: server.Client(), Model: "fixture"}
	_, err := g.Generate(ctx, model.Input{Text: "sample"})
	if !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("want the deadline to expire, got %v", err)
	}
	fmt.Println("timeout: explanation unavailable")
	return nil
}

func checkRetry(budget time.Duration) error {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := calls.Add(1)
		switch n {
		case 1, 2:
			w.Header().Set("Retry-After", fmt.Sprint(2-n))
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			model.ReplyJSON(w, model.Reply{Model: "fixture", Finish: "stop", Text: fmt.Sprintf("variant-%d", n)})
		}
	}))
	defer server.Close()
	g := model.Client{Endpoint: server.URL, HTTP: server.Client(), Model: "fixture"}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	first, err := retry(ctx, g, model.Input{Text: "sample"})
	if err != nil {
		return err
	}
	second, err := g.Generate(ctx, model.Input{Text: "sample"})
	if err != nil {
		return err
	}
	fmt.Printf("success=%q; fresh call=%q\n", first.Text, second.Text)
	if calls.Load() != 4 || first.Text == second.Text {
		return errors.New("unexpected retry scenario")
	}
	return nil
}
