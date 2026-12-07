package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"strconv"
)

var modes = []string{"baseline", "rules", "skills"}

type run struct {
	phase, task, mode string
	attempt           int
	testOK, reviewOK  bool
	minutes, cost     float64
}

func fixture(tasks int) []run {
	out := make([]run, 0, tasks*3*3+3*3*3)
	for phase, n := range map[string]int{"main": tasks, "holdout": 3} {
		for i := 1; i <= n; i++ {
			for m, mode := range modes {
				for retry := 1; retry <= 3; retry++ {
					score := (3*i + retry) % 10
					if phase == "holdout" {
						score = (score + 2) % 10
					}
					bound := []int{5, 7, 8}[m]
					out = append(out, run{
						phase: phase, task: fmt.Sprintf("%s-%02d", phase, i), mode: mode, attempt: retry,
						testOK: score <= bound, reviewOK: score < bound,
						minutes: float64(5 + score - m), cost: float64(10-m*2+score) / 1000,
					})
				}
			}
		}
	}
	return out
}

func readObservations(r io.Reader) ([]run, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = 8
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	want := []string{"phase", "task", "mode", "attempt", "tests", "review", "minutes", "usd"}
	for i, name := range want {
		if header[i] != name {
			return nil, fmt.Errorf("column %d must be %s", i+1, name)
		}
	}
	out := make([]run, 0)
	seen := make(map[string]bool)
	taskPhase := make(map[string]string)
	for {
		f, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if f[0] != "main" && f[0] != "holdout" {
			return nil, errors.New("unknown phase")
		}
		if f[1] == "" {
			return nil, errors.New("empty task id")
		}
		if old, ok := taskPhase[f[1]]; ok && old != f[0] {
			return nil, errors.New("task overlaps holdout")
		}
		taskPhase[f[1]] = f[0]
		if f[2] != "baseline" && f[2] != "rules" && f[2] != "skills" {
			return nil, errors.New("unknown mode")
		}
		attempt, e0 := strconv.Atoi(f[3])
		testOK, e1 := strconv.ParseBool(f[4])
		reviewOK, e2 := strconv.ParseBool(f[5])
		minutes, e3 := strconv.ParseFloat(f[6], 64)
		cost, e4 := strconv.ParseFloat(f[7], 64)
		if err := errors.Join(e0, e1, e2, e3, e4); err != nil {
			return nil, err
		}
		if attempt < 1 || attempt > 3 || minutes < 0 || cost < 0 || math.IsNaN(minutes+cost) || math.IsInf(minutes+cost, 0) {
			return nil, errors.New("invalid measurement")
		}
		key := fmt.Sprintf("%s/%s/%s/%d", f[0], f[1], f[2], attempt)
		if seen[key] {
			return nil, errors.New("duplicate observation")
		}
		seen[key] = true
		out = append(out, run{phase: f[0], task: f[1], mode: f[2], attempt: attempt, testOK: testOK, reviewOK: reviewOK, minutes: minutes, cost: cost})
	}
	if len(out) == 0 {
		return nil, errors.New("no observations")
	}
	return out, nil
}

func report(data []run, phase, mode string) {
	var solved, total int
	var cost, time float64
	tasks := make(map[string]bool)
	accepted := make(map[string]bool)
	for _, r := range data {
		if r.phase != phase || r.mode != mode {
			continue
		}
		total++
		tasks[r.task] = true
		cost += r.cost
		if r.testOK && r.reviewOK {
			solved++
			accepted[r.task] = true
			time += r.minutes
		}
	}
	if total == 0 {
		return
	}
	fmt.Printf("%s %s accepted-runs=%d/%d any-pass-tasks=%d/%d", phase, mode, solved, total, len(accepted), len(tasks))
	if solved == 0 {
		fmt.Println(" usd-per-accepted=n/a merge-minutes=n/a")
		return
	}
	fmt.Printf(" usd-per-accepted=%.3f merge-minutes=%.1f\n", cost/float64(solved), time/float64(solved))
}

func main() {
	log.SetFlags(0)
	filename := flag.String("observations", "", "optional CSV input")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: ai21 [-observations file] marketplace|investor")
	}
	tasks := 12
	if flag.Arg(0) == "investor" {
		tasks = 10
	} else if flag.Arg(0) != "marketplace" {
		log.Fatal("unknown project")
	}
	data := fixture(tasks)
	source := "fixture-v1"
	if *filename != "" {
		handle, err := os.Open(*filename)
		if err != nil {
			log.Fatal(err)
		}
		results, readErr := readObservations(handle)
		if err := errors.Join(readErr, handle.Close()); err != nil {
			log.Fatal(err)
		}
		data = results
		source = "csv"
	}
	fmt.Printf("project=%s source=%s observations=%d\n", flag.Arg(0), source, len(data))
	for _, phase := range []string{"main", "holdout"} {
		for _, mode := range modes {
			report(data, phase, mode)
		}
	}
}
