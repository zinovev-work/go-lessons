package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"example.com/go-lessons/ai/model"
)

type session struct {
	Project string       `json:"project"`
	Subject string       `json:"subject"`
	Period  string       `json:"period"`
	History []model.Turn `json:"history"`
}

func newSession(project string) (session, error) {
	s := session{Project: project, Subject: "shop-17"}
	switch project {
	case "marketplace":
	case "investor":
		s.Subject = "account-a"
	default:
		return session{}, errors.New("unknown project")
	}
	return s, nil
}

func (s session) needsPeriod() bool {
	return s.Period == ""
}

func start(path string, s session) error {
	if s.needsPeriod() {
		fmt.Println("clarification=За какой месяц нужен отчёт? model_called=false")
		return nil
	}
	if _, err := time.Parse("2006-01", s.Period); err != nil {
		return errors.New("period must be a valid year and month (YYYY-MM)")
	}

	s.History = []model.Turn{
		{User: "Покажи отчёт по выбранному объекту", Assistant: "За какой месяц нужен отчёт?"},
		{User: "Покажи отчёт за " + s.Period, Assistant: "Запомнил выбранный месяц."},
		{User: "Что входит в отчёт?", Assistant: "Сначала приводится итог, затем пояснения по месяцам."},
		{User: "Запомни, что мне нужна краткая форма", Assistant: "Подготовлю краткую форму."},
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	writeErr := json.NewEncoder(file).Encode(s)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("save session: %w", errors.Join(err, os.Remove(path)))
	}
	fmt.Printf("saved subject=%s period=%s turns=%d\n", s.Subject, s.Period, len(s.History))
	return nil
}

func restore(path string, expected session) (session, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return session{}, fmt.Errorf("read session: %w", err)
	}
	var saved session
	if err := json.Unmarshal(data, &saved); err != nil {
		return session{}, fmt.Errorf("decode session: %w", err)
	}
	if saved.Project != expected.Project || saved.Subject != expected.Subject {
		return session{}, errors.New("session does not belong to the selected project and subject")
	}
	if _, err := time.Parse("2006-01", saved.Period); err != nil {
		return session{}, errors.New("session needs a valid year and month")
	}
	if len(saved.History) == 0 {
		return session{}, errors.New("session needs completed history")
	}
	return saved, nil
}

func requests(s session) (model.Input, model.Input) {
	full := model.Input{
		Instruction: fmt.Sprintf("Ответь кратко. Сохрани объект %s и период %s; не выдумывай суммы.", s.Subject, s.Period),
		Text:        "Повтори итог для того же объекта и периода",
		History:     s.History,
	}
	compact := full
	compact.History = s.History[len(s.History)-1:]
	return full, compact
}

func simulatedEndpoint(s session) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) < 2 {
			http.Error(w, "invalid messages", http.StatusBadRequest)
			return
		}
		first := request.Messages[0]
		hasSelection := strings.Contains(first.Content, s.Subject) && strings.Contains(first.Content, s.Period)
		if first.Role != "system" || !hasSelection {
			http.Error(w, "missing session state", http.StatusBadRequest)
			return
		}
		var words int
		for _, message := range request.Messages {
			words += len(strings.Fields(message.Content))
		}
		model.ReplyJSON(w, model.Reply{
			Model:  "dialog-fixture",
			Text:   fmt.Sprintf("Выбран объект %s за %s.", s.Subject, s.Period),
			Finish: "stop",
			Usage:  model.Usage{InputTokens: words},
		})
	}))
}

func compare(ctx context.Context, s session, real bool) error {
	client := model.Client{HTTP: &http.Client{Timeout: 15 * time.Second}}
	unit := "fixture_words"
	if real {
		unit = "api_input_tokens"
		client.Model, client.Key = os.Getenv("MODEL_NAME"), os.Getenv("OPENAI_API_KEY")
		if client.Model == "" || client.Key == "" {
			return errors.New("MODEL_NAME and OPENAI_API_KEY are required with -real")
		}
		client.Endpoint = "https://api.openai.com/v1/chat/completions"
	} else {
		server := simulatedEndpoint(s)
		defer server.Close()
		client.Model, client.Endpoint = "dialog-fixture", server.URL
	}

	full, compact := requests(s)
	for _, variant := range []struct {
		name  string
		input model.Input
	}{{"full", full}, {"compact", compact}} {
		reply, err := client.Generate(ctx, variant.input)
		if err != nil {
			return fmt.Errorf("generate %s reply: %w", variant.name, err)
		}
		fmt.Printf("%s model=%s turns=%d %s=%d\n", variant.name, reply.Model, len(variant.input.History), unit, reply.Usage.InputTokens)
		fmt.Printf("reply=%q\n", reply.Text)
	}
	return nil
}

func run(ctx context.Context, args []string, period string, real bool) error {
	if len(args) != 3 {
		return errors.New("usage: ai09b [-period YYYY-MM] [-real] start|compare marketplace|investor state.json")
	}
	action, project, path := args[0], args[1], args[2]
	s, err := newSession(project)
	if err != nil {
		return err
	}
	switch action {
	case "start":
		s.Period = period
		return start(path, s)
	case "compare":
		saved, err := restore(path, s)
		if err != nil {
			return err
		}
		return compare(ctx, saved, real)
	default:
		return errors.New("unknown action")
	}
}

func main() {
	period := flag.String("period", "", "period selected by the user for the new session (YYYY-MM)")
	real := flag.Bool("real", false, "compare with the real Chat Completions API")
	flag.Parse()
	if err := run(context.Background(), flag.Args(), *period, *real); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
