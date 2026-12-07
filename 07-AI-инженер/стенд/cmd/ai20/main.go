package main

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type task struct {
	typeName string
	field    string
}

type candidate struct {
	paths      []string
	amountType string
}

func review(c candidate) []string {
	issues := make([]string, 0)
	for _, name := range c.paths {
		if name != "record.go" {
			issues = append(issues, "unexpected change "+name)
		}
	}
	if c.amountType != "int64" {
		issues = append(issues, "money contract")
	}
	return issues
}

func source(t task, amount string) string {
	return fmt.Sprintf("package sample\ntype %s struct { AmountKopecks %s; %s string }\n", t.typeName, amount, t.field)
}

func verifyField(raw string, t task) error {
	parsed, err := parser.ParseFile(token.NewFileSet(), "record.go", raw, 0)
	if err != nil {
		return err
	}
	var found bool
	ast.Inspect(parsed, func(n ast.Node) bool {
		field, ok := n.(*ast.Field)
		if ok && len(field.Names) == 1 && field.Names[0].Name == t.field {
			found = true
		}
		return true
	})
	if !found {
		return fmt.Errorf("missing field %s", t.field)
	}
	return nil
}

func allowedEndpoint(raw string) bool {
	// The fixture compares canonical endpoint identifiers, not arbitrary URLs.
	return raw == "model-fixture"
}

func testCandidate(ctx context.Context, dir string, t task, c candidate) error {
	raw := source(t, c.amountType)
	if err := verifyField(raw, t); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "record.go"), []byte(raw), 0o600); err != nil {
		return err
	}
	test := fmt.Sprintf("package sample\nimport \"testing\"\nfunc TestNewField(t *testing.T) { row := %s{%s: \"demo\"}; if row.%s != \"demo\" { t.Fatal(row) }; var _ int64 = row.AmountKopecks }\n",
		t.typeName, t.field, t.field)
	if err := os.WriteFile(filepath.Join(dir, "record_test.go"), []byte(test), 0o600); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "go", "test", "./...")
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"TMPDIR=" + os.TempDir(),
		"GOWORK=off",
		"GOPROXY=off",
		"GOTOOLCHAIN=local",
	}
	return cmd.Run()
}

func run(project string) error {
	t := task{typeName: "Product", field: "Label"}
	if project == "investor" {
		t = task{typeName: "Position", field: "Source"}
	} else if project != "marketplace" {
		return errors.New("unknown project")
	}
	without := candidate{paths: []string{"record.go", "migrations/legacy.sql"}, amountType: "float64"}
	with := candidate{paths: []string{"record.go"}, amountType: "int64"}
	fmt.Printf("project=%s requested-field=%s\n", project, t.field)
	fmt.Printf("baseline attempts=2 fixture-time=7s review=%s\n", strings.Join(review(without), ", "))
	dir, err := os.MkdirTemp("", "ai20-sandbox-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/fixture\n\ngo 1.23\n"), 0o600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := testCandidate(ctx, dir, t, with); err != nil {
		return fmt.Errorf("acceptance test: %w", err)
	}
	fmt.Printf("rules attempts=1 fixture-time=4s review-issues=%d go-test=pass\n", len(review(with)))
	fmt.Printf("network-policy model-fixture=%t unrelated=%t\n", allowedEndpoint("model-fixture"), allowedEndpoint("unrelated"))
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai20 marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
