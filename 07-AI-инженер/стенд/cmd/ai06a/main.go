package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// runner simulates an in-process model.Generator without opening local TCP sockets.
type runner interface {
	call(ctx context.Context, role, input string) (string, error)
}

type scriptedRunner struct {
	mu      sync.Mutex
	calls   int
	replies map[string][]string
}

func (s *scriptedRunner) call(ctx context.Context, role, input string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	q := s.replies[role]
	if len(q) == 0 {
		return input + "=ok", nil
	}
	out := q[0]
	s.replies[role] = q[1:]
	return out, nil
}

func routeRequest(ctx context.Context, r runner, allowed []string, text string) (string, error) {
	lane, err := r.call(ctx, "router", text)
	if err != nil {
		return "", err
	}
	if !slices.Contains(allowed, lane) {
		return "manual", nil
	}
	return lane, nil
}

func runChainWithGate(ctx context.Context, r runner, raw string, gate func(string) bool) (string, error) {
	extracted, err := r.call(ctx, "extract", raw)
	if err != nil {
		return "", err
	}
	if !gate(extracted) {
		return "", errors.New("chain gate rejected extraction")
	}
	return r.call(ctx, "draft", extracted)
}

func fanOutSections(ctx context.Context, r runner, items []string, limit int) ([]string, int32, error) {
	if limit <= 0 {
		return nil, 0, errors.New("concurrency limit must be positive")
	}
	sem := make(chan struct{}, limit)
	out := make([]string, len(items))
	var wg sync.WaitGroup
	var active, peak atomic.Int32
	var firstErr error
	var errOnce sync.Once

	for i, item := range items {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return nil, peak.Load(), ctx.Err()
		}
		wg.Add(1)
		go func(idx int, part string) {
			defer wg.Done()
			defer func() { <-sem }()
			n := active.Add(1)
			for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
			}
			res, err := r.call(ctx, "worker", part)
			active.Add(-1)
			if err != nil {
				errOnce.Do(func() { firstErr = err })
				return
			}
			out[idx] = res
		}(i, item)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, peak.Load(), firstErr
	}
	return out, peak.Load(), nil
}

func refineLoop(ctx context.Context, r runner, seed string, maxRounds int, accept func(string) string) (string, int, error) {
	feedback := seed
	for round := 1; round <= maxRounds; round++ {
		draft, err := r.call(ctx, "generator", feedback)
		if err != nil {
			return "", round, err
		}
		issue := accept(draft)
		if issue == "" {
			return draft, round, nil
		}
		critic, err := r.call(ctx, "critic", draft+"|"+issue)
		if err != nil {
			return "", round, err
		}
		feedback = critic
	}
	return "", maxRounds, errors.New("evaluator limit reached")
}

func run(project string) error {
	var allowed []string
	var items []string
	var expectedAmount string
	var replies map[string][]string

	switch project {
	case "marketplace":
		allowed = []string{"refund", "delivery"}
		items = []string{"policy", "stock", "sla"}
		expectedAmount = "12500"
		replies = map[string][]string{
			"router":    {"refund"},
			"extract":   {"sku=M-17 amount=12500", "sku=BAD amount=0"},
			"draft":     {"Возврат M-17 на 12500 копеек"},
			"worker":    nil,
			"generator": {"Возврат M-17 около 125 рублей", "Возврат M-17 ровно 12500 копеек"},
			"critic":    {"укажи сумму 12500 в копейках"},
		}
	case "investor":
		allowed = []string{"tax", "dividend"}
		items = []string{"currency", "fee", "settlement"}
		expectedAmount = "45000"
		replies = map[string][]string{
			"router":    {"dividend"},
			"extract":   {"code=ALFA amount=45000", "code=BAD amount=0"},
			"draft":     {"Дивиденд ALFA на 45000 копеек"},
			"worker":    nil,
			"generator": {"Дивиденд ALFA примерно 450 рублей", "Дивиденд ALFA ровно 45000 копеек"},
			"critic":    {"укажи сумму 45000 в копейках"},
		}
	default:
		return errors.New("unknown project")
	}

	ctx := context.Background()
	sim := &scriptedRunner{replies: replies}

	lane, err := routeRequest(ctx, sim, allowed, "вход")
	if err != nil {
		return err
	}
	fmt.Printf("project=%s route=%s\n", project, lane)

	gate := func(s string) bool { return strings.Contains(s, "amount="+expectedAmount) }
	summary, err := runChainWithGate(ctx, sim, "raw-ok", gate)
	if err != nil {
		return err
	}
	fmt.Printf("chain_ok=%q\n", summary)

	_, badErr := runChainWithGate(ctx, sim, "raw-bad", gate)
	fmt.Printf("chain_gate_stopped=%t err=%q\n", badErr != nil, badErr)

	parts, peak, err := fanOutSections(ctx, sim, items, 2)
	if err != nil {
		return err
	}
	fmt.Printf("fanout parts=%d peak<=2:%t merged=%s\n", len(parts), peak <= 2, strings.Join(parts, ","))

	refined, rounds, err := refineLoop(ctx, sim, "draft", 3, func(s string) string {
		if !strings.Contains(s, expectedAmount) {
			return "missing exact minor units"
		}
		return ""
	})
	if err != nil {
		return err
	}
	fmt.Printf("evaluator rounds=%d accepted=%q\n", rounds, refined)
	fmt.Printf("total_model_calls=%d\n", sim.calls)
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai06a marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
