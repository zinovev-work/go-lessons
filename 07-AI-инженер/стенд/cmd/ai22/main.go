package main

import (
	"bufio"
	"embed"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"strings"
)

//go:embed skills/*/SKILL.md
var content embed.FS

type skill struct {
	name        string
	description string
	file        string
}

func discover(name string) (skill, error) {
	file := path.Join("skills", name, "SKILL.md")
	f, err := content.Open(file)
	if err != nil {
		return skill{}, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	if !scanner.Scan() || scanner.Text() != "---" {
		return skill{}, errors.New("skill has no metadata block")
	}
	for scanner.Scan() {
		if scanner.Text() == "---" {
			break
		}
		if description, ok := strings.CutPrefix(scanner.Text(), "description: "); ok {
			return skill{name: name, description: description, file: file}, nil
		}
	}
	return skill{}, errors.New("skill has no description")
}

func selectSkill(skills []skill, kind string) (string, bool, error) {
	for _, metadata := range skills {
		if strings.HasSuffix(metadata.description, "пометкой "+kind+".") {
			full, err := content.ReadFile(metadata.file)
			if err != nil {
				return "", false, err
			}
			if !strings.Contains(string(full), "go test ./...") {
				return "", false, errors.New("selected skill lacks its test step")
			}
			return metadata.name, true, nil
		}
	}
	return "none", false, nil
}

func run(project string) error {
	var cases []string
	switch project {
	case "marketplace":
		cases = []string{"миграция", "обработчик", "обработчик"}
	case "investor":
		cases = []string{"обработчик", "миграция", "миграция"}
	default:
		return errors.New("unknown project")
	}
	metadata := make([]skill, 0, 2)
	for _, name := range []string{"add-migration", "add-handler"} {
		item, err := discover(name)
		if err != nil {
			return err
		}
		metadata = append(metadata, item)
	}
	for i, kind := range cases {
		selected, loaded, err := selectSkill(metadata, kind)
		if err != nil {
			return err
		}
		if !loaded {
			return errors.New("expected an applicable skill")
		}
		fmt.Printf("task=%d kind=%s skill=%s loaded=%t\n", i+1, kind, selected, loaded)
	}
	type trial struct{ steps, reviewIssues int }
	modes := []struct {
		name  string
		cases []trial
	}{
		{name: "without skills", cases: []trial{{steps: 6, reviewIssues: 1}, {steps: 4, reviewIssues: 1}, {steps: 5, reviewIssues: 1}}},
		{name: "with skills", cases: []trial{{steps: 4, reviewIssues: 1}, {steps: 3}, {steps: 4}}},
	}
	for _, mode := range modes {
		var steps, issues int
		for _, row := range mode.cases {
			steps += row.steps
			issues += row.reviewIssues
		}
		fmt.Printf("%s: tasks=%d steps=%d review-issues=%d\n", mode.name, len(mode.cases), steps, issues)
	}
	selected, loaded, err := selectSkill(metadata, "редактура")
	if err != nil {
		return err
	}
	fmt.Printf("unrelated: skill=%s loaded=%t\n", selected, loaded)
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai22 marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
