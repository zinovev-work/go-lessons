package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type sliceTask struct {
	ID         string
	Branch     string
	WriteFiles []string
}

// findOverlaps detects files claimed by more than one parallel worker.
func findOverlaps(tasks []sliceTask) []string {
	owner := make(map[string]string)
	var overlaps []string
	for _, t := range tasks {
		for _, path := range t.WriteFiles {
			if prev, exists := owner[path]; exists {
				overlaps = append(overlaps, fmt.Sprintf("%s(%s,%s)", path, prev, t.ID))
			}
			owner[path] = t.ID
		}
	}
	return overlaps
}

// reviewerVerdict checks a candidate diff in a fresh context without author history.
func reviewerVerdict(allowed []string, changed []string, testPassed bool) (bool, string) {
	if !testPassed {
		return false, "tests failed"
	}
	allowSet := make(map[string]bool, len(allowed))
	for _, p := range allowed {
		allowSet[p] = true
	}
	for _, p := range changed {
		if !allowSet[p] {
			return false, "unexpected path " + p
		}
	}
	return true, "approved"
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"GIT_AUTHOR_NAME=Course",
		"GIT_AUTHOR_EMAIL=course@example.com",
		"GIT_COMMITTER_NAME=Course",
		"GIT_COMMITTER_EMAIL=course@example.com",
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w (%s)", args, err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func demoWorktrees(ctx context.Context, project string, tasks []sliceTask) error {
	root, err := os.MkdirTemp("", "ai22a-repo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)

	repo := filepath.Join(root, "main-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return err
	}
	if _, err := runGit(ctx, repo, "init", "-b", "main"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# "+project+"\n"), 0o600); err != nil {
		return err
	}
	if _, err := runGit(ctx, repo, "add", "README.md"); err != nil {
		return err
	}
	if _, err := runGit(ctx, repo, "commit", "-m", "Initial commit"); err != nil {
		return err
	}

	var worktrees []string
	for _, t := range tasks {
		wt := filepath.Join(root, "wt-"+t.ID)
		if _, err := runGit(ctx, repo, "worktree", "add", "-b", t.Branch, wt, "main"); err != nil {
			return err
		}
		worktrees = append(worktrees, wt)
		for _, f := range t.WriteFiles {
			if err := os.WriteFile(filepath.Join(wt, f), []byte("package sample\n// "+t.ID+"\n"), 0o600); err != nil {
				return err
			}
		}
		if _, err := runGit(ctx, wt, "add", "."); err != nil {
			return err
		}
		if _, err := runGit(ctx, wt, "commit", "-m", "Add "+t.ID); err != nil {
			return err
		}
	}

	listed, err := runGit(ctx, repo, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}
	count := strings.Count(listed, "worktree ")
	fmt.Printf("worktrees_active=%d isolated=true\n", count)

	for _, t := range tasks {
		if _, err := runGit(ctx, repo, "merge", "--no-ff", t.Branch, "-m", "Merge "+t.Branch); err != nil {
			return err
		}
	}
	for i, wt := range worktrees {
		if _, err := runGit(ctx, repo, "worktree", "remove", wt); err != nil {
			return err
		}
		if _, err := runGit(ctx, repo, "branch", "-d", tasks[i].Branch); err != nil {
			return err
		}
	}
	files, err := runGit(ctx, repo, "ls-files")
	if err != nil {
		return err
	}
	fmt.Printf("merged_files=%s\n", strings.ReplaceAll(files, "\n", ","))
	return nil
}

func run(project string) error {
	var tasks []sliceTask
	var shared []sliceTask

	switch project {
	case "marketplace":
		tasks = []sliceTask{
			{ID: "worker-1", Branch: "feat/label", WriteFiles: []string{"label.go"}},
			{ID: "worker-2", Branch: "feat/promo", WriteFiles: []string{"promo.go"}},
		}
		shared = []sliceTask{
			{ID: "worker-1", Branch: "a", WriteFiles: []string{"routes.go", "label.go"}},
			{ID: "worker-2", Branch: "b", WriteFiles: []string{"routes.go", "promo.go"}},
		}
	case "investor":
		tasks = []sliceTask{
			{ID: "worker-1", Branch: "feat/source", WriteFiles: []string{"source.go"}},
			{ID: "worker-2", Branch: "feat/dividend", WriteFiles: []string{"dividend.go"}},
		}
		shared = []sliceTask{
			{ID: "worker-1", Branch: "a", WriteFiles: []string{"report.go", "source.go"}},
			{ID: "worker-2", Branch: "b", WriteFiles: []string{"report.go", "dividend.go"}},
		}
	default:
		return errors.New("unknown project")
	}

	fmt.Printf("project=%s parallel_overlaps=%d\n", project, len(findOverlaps(tasks)))
	fmt.Printf("shared_hotfile_overlaps=%s\n", strings.Join(findOverlaps(shared), ","))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := demoWorktrees(ctx, project, tasks); err != nil {
		return err
	}

	ok, reason := reviewerVerdict(tasks[0].WriteFiles, tasks[0].WriteFiles, true)
	bad, badReason := reviewerVerdict(tasks[0].WriteFiles, append(tasks[0].WriteFiles, "go.mod"), true)
	fmt.Printf("fresh_reviewer ok=%t (%s); extra_file ok=%t (%s)\n", ok, reason, bad, badReason)
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai22a marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
