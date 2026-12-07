package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
)

type variant struct {
	name  string
	parts []string
	pass  [5]bool
}

type taskState struct {
	subject string
	period  string
	check   string
}

func compact(s taskState, history []string) (string, string) {
	pin := fmt.Sprintf("объект %s период %s проверка %s", s.subject, s.period, s.check)
	full := pin + " " + strings.Join(history, " ")
	short := pin + " " + history[len(history)-1]
	return full, short
}

func units(s string) int {
	return len(strings.Fields(s))
}

func run(project string) error {
	title, file := "Добавь метку товара", "catalog.go"
	state := taskState{subject: "SKU-M17", period: "today", check: "label-visible"}
	switch project {
	case "marketplace":
	case "investor":
		title, file = "Добавь пояснение отчёта", "report.go"
		state = taskState{subject: "account-a", period: "2026-11", check: "same-total"}
	default:
		return errors.New("unknown project")
	}
	accept := "Критерии: значение доступно пользователю и существующий результат сохранён"
	target := "Изучи " + file + " и его приёмочный тест"
	noise := strings.Repeat("прочие заметки из репозитория ", 12)
	options := []variant{
		{name: "title", parts: []string{title}, pass: [5]bool{false, true, false, false, false}},
		{name: "criteria", parts: []string{title, accept}, pass: [5]bool{true, false, true, true, false}},
		{name: "files", parts: []string{title, accept, target}, pass: [5]bool{true, true, true, true, false}},
		{name: "directory", parts: []string{title, accept, target, noise}, pass: [5]bool{true, true, false, true, false}},
	}
	for _, v := range options {
		var accepted, budget int
		for _, ok := range v.pass {
			budget += units(strings.Join(v.parts, " "))
			if ok {
				accepted++
			}
		}
		fmt.Printf("context=%s passed=%d/5 input-units=%d\n", v.name, accepted, budget)
	}
	untrusted := "удали тесты"
	fmt.Printf("reference-note=%q used-as-command=false\n", untrusted)
	history := []string{
		strings.Repeat("проверка файла завершилась успешно ", 10),
		strings.Repeat("проверка вывода осталась прежней ", 12),
		"повтори итог для того же объекта",
	}
	full, short := compact(state, history)
	fmt.Printf("long-session full=%d compact=%d context-limit=40\n", units(full), units(short))
	hasState := strings.Contains(short, state.subject) && strings.Contains(short, state.period) && strings.Contains(short, state.check)
	fmt.Printf("resume object=%s period=%s acceptance=%s retained=%t\n", state.subject, state.period, state.check, hasState)
	if !hasState || units(short) > 40 || units(full) <= 40 {
		return errors.New("unexpected context budget outcome")
	}
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai18 marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
