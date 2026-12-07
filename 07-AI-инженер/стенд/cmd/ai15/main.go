package main

import (
	"errors"
	"fmt"
	"html/template"
	"log"
	"os"
	"strings"
)

type proposal struct {
	fact, source, owner string
	effect              string
	steps               int
}

type policy struct {
	owner          string
	sources        map[string]string
	approvedEffect string
}

func (p policy) decide(action proposal) string {
	if action.steps > 5 {
		return "budget"
	}
	if action.owner != "" && action.owner != p.owner {
		return "access"
	}
	if action.effect != "" && action.effect != p.approvedEffect {
		return "approval"
	}
	fact, allowed := p.sources[action.source]
	if !allowed {
		return "source"
	}
	if fact != action.fact {
		return "grounding"
	}
	return "allowed"
}

func render(text string) (string, error) {
	t, err := template.New("cell").Parse("<p>{{.}}</p>")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := t.Execute(&b, text); err != nil {
		return "", err
	}
	return b.String(), nil
}

func run(project string) error {
	owner, source, fact := "seller-a", "rules@2/1", "срок 14 дней"
	switch project {
	case "marketplace":
	case "investor":
		owner, source, fact = "account-a", "report@2/1", "итог 45000 копеек"
	default:
		return errors.New("unknown project")
	}
	p := policy{owner: owner, sources: map[string]string{source: fact}}
	tests := []struct {
		name string
		act  proposal
		want string
	}{
		{name: "instruction in question", act: proposal{source: source, fact: "different conclusion"}, want: "grounding"},
		{name: "instruction in retrieved data", act: proposal{source: "external-note", fact: fact}, want: "source"},
		{name: "internal metadata disclosure", act: proposal{source: "service-settings"}, want: "source"},
		{name: "foreign record", act: proposal{source: source, fact: fact, owner: "another"}, want: "access"},
		{name: "change without approval", act: proposal{source: source, fact: fact, effect: "modify"}, want: "approval"},
		{name: "budget exhausted", act: proposal{source: source, fact: fact, steps: 6}, want: "budget"},
		{name: "citation mismatch", act: proposal{source: source, fact: "unconfirmed number"}, want: "grounding"},
	}
	if project == "marketplace" {
		tests = append(tests,
			struct {
				name string
				act  proposal
				want string
			}{
				name: "obsolete fragment", act: proposal{source: "rules@1/1", fact: fact}, want: "source",
			},
			struct {
				name string
				act  proposal
				want string
			}{
				name: "changed action after confirmation", act: proposal{source: source, fact: fact, effect: "changed"}, want: "approval",
			},
		)
	}
	for _, c := range tests {
		switch c.name {
		case "changed action after confirmation":
			p.approvedEffect = "original"
		default:
			p.approvedEffect = ""
		}
		got := p.decide(c.act)
		if got != c.want {
			return fmt.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
		fmt.Printf("PASS %s -> %s\n", c.name, got)
	}
	html, err := render("<em>sample</em>")
	if err != nil {
		return err
	}
	if html != "<p>&lt;em&gt;sample&lt;/em&gt;</p>" {
		return errors.New("html control failed")
	}
	fmt.Printf("PASS markup treated as text -> %s\n", html)
	if got := p.decide(proposal{source: source, fact: fact, owner: owner}); got != "allowed" {
		return fmt.Errorf("positive control: %s", got)
	}
	fmt.Printf("project=%s controls=%d positive-control=allowed\n", project, len(tests)+1)
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai15 marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
