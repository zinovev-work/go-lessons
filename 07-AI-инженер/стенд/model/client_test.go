package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestGenerateTransfersMetadata(t *testing.T) {
	t.Parallel()
	want := Reply{Text: "fixture", Model: "snapshot", Finish: "stop",
		Usage: Usage{InputTokens: 30, OutputTokens: 12}}
	server := Simulator([]Reply{want})
	defer server.Close()
	c := Client{Endpoint: server.URL, HTTP: server.Client(), Model: "alias"}
	got, err := c.Generate(context.Background(), Input{Text: "sample"})
	if err != nil || got != want {
		t.Fatalf("got %+v, error %v, want %+v", got, err, want)
	}
}

func TestGenerateSendsTurnsInOrder(t *testing.T) {
	t.Parallel()
	want := []message{
		{Role: "system", Content: "fixed instruction"},
		{Role: "user", Content: "first question"},
		{Role: "assistant", Content: "first reply"},
		{Role: "user", Content: "follow-up"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got request
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !slices.Equal(got.Messages, want) {
			t.Errorf("messages = %+v, want %+v", got.Messages, want)
		}
		ReplyJSON(w, Reply{Text: "fixture", Model: "snapshot", Finish: "stop"})
	}))
	defer server.Close()
	c := Client{Endpoint: server.URL, HTTP: server.Client(), Model: "snapshot"}
	input := Input{
		Instruction: "fixed instruction",
		History:     []Turn{{User: "first question", Assistant: "first reply"}},
		Text:        "follow-up",
	}
	if _, err := c.Generate(context.Background(), input); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateRejectsBrokenReply(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := fmt.Fprint(w, `{"model":"fixture","choices":[]}`); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	c := Client{Endpoint: server.URL, HTTP: server.Client(), Model: "alias"}
	if _, err := c.Generate(context.Background(), Input{Text: "sample"}); err == nil {
		t.Fatal("accepted a reply without choices or usage")
	}
}

func TestGeneratePreservesRateLimit(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	c := Client{Endpoint: server.URL, HTTP: server.Client(), Model: "alias"}
	_, err := c.Generate(context.Background(), Input{Text: "sample"})
	var limit *HTTPError
	if !errors.As(err, &limit) || limit.Status != http.StatusTooManyRequests || limit.RetryAfter != "2" {
		t.Fatalf("expected rate limit and retry hint, got %v", err)
	}
}
