package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"example.com/go-lessons/ai/model"
)

type question struct {
	facts int
}

type observation struct {
	good, count, paidInput, logicalInput int
	cost                                 float64
	first, total                         time.Duration
}

func sample(set []question, routeAt int, cache, measure bool) observation {
	r := observation{count: len(set)}
	for _, q := range set {
		strong := q.facts >= routeAt
		inputRate, outputRate, first := 1.0, 4.0, 2*time.Millisecond
		if strong {
			inputRate, outputRate, first = 4, 16, 4*time.Millisecond
		}
		if strong || q.facts < 3 {
			r.good++
		}
		usage := model.Usage{InputTokens: 100 + q.facts*8, OutputTokens: 12}
		r.logicalInput += usage.InputTokens
		if cache {
			usage.InputTokens -= 60
			r.cost += model.CostUSD(model.Usage{InputTokens: 60}, inputRate/4, 0)
		}
		r.paidInput += usage.InputTokens
		r.cost += model.CostUSD(usage, inputRate, outputRate)
		if measure {
			start := time.Now()
			time.Sleep(first)
			r.first += time.Since(start)
			time.Sleep(2 * time.Millisecond)
			r.total += time.Since(start)
		}
	}
	return r
}

func choose(tune []question) int {
	best, lowestCost := 1, sample(tune, 1, true, false).cost
	for threshold := 2; threshold <= 5; threshold++ {
		r := sample(tune, threshold, true, false)
		if r.good == r.count && r.cost < lowestCost {
			best, lowestCost = threshold, r.cost
		}
	}
	return best
}

func endpoint(online bool, text string) http.Handler {
	mux := http.NewServeMux()
	routes := map[string]string{"/catalog": "catalog ok", "/orders": "orders ok", "/assistant": text}
	if !online {
		routes["/assistant"] = "открой исходные данные"
	}
	for path, body := range routes {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
			if _, err := io.WriteString(w, body); err != nil {
				log.Print("response interrupted")
			}
		})
	}
	return mux
}

func probe(text string) error {
	h := endpoint(false, text)
	for _, path := range []string{"/catalog", "/orders", "/assistant"} {
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		fmt.Printf("disabled %s: http=%d body=%q\n", path, res.Code, res.Body.String())
		if res.Code != http.StatusOK || res.Body.String() == text {
			return errors.New("fallback state was not isolated")
		}
	}
	return nil
}

func printRun(name string, r observation) {
	fmt.Printf("%s good=%d/%d logical-input=%d regular-input=%d avg-usd=%.6f\n",
		name, r.good, r.count, r.logicalInput, r.paidInput, r.cost/float64(r.count))
	fmt.Printf("%s mean-first=%s mean-total=%s\n", name,
		(r.first / time.Duration(r.count)).Round(time.Microsecond),
		(r.total / time.Duration(r.count)).Round(time.Microsecond))
}

func run(project string) error {
	tune := []question{{facts: 1}, {facts: 2}, {facts: 3}, {facts: 4}}
	hold := []question{{facts: 2}, {facts: 3}, {facts: 1}, {facts: 5}}
	explanation := "проверенные правила"
	if project == "investor" {
		hold = []question{{facts: 1}, {facts: 1}, {facts: 2}, {facts: 4}}
		explanation = "проверенный отчёт"
	} else if project != "marketplace" {
		return errors.New("unknown project")
	}
	threshold := choose(tune)
	fmt.Printf("project=%s route-strong-from=%d\n", project, threshold)
	printRun("strong", sample(hold, 1, false, true))
	printRun("cache", sample(hold, 1, true, true))
	printRun("routed", sample(hold, threshold, true, true))
	fmt.Println("assistant-slo: first<=1s, orders-slo: availability>=99.9%")
	return probe(explanation)
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai14 marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
