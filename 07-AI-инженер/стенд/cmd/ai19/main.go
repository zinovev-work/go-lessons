package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
)

type answer struct {
	topic string
	good  bool
}

func shadow(count, bad int) []answer {
	out := make([]answer, 0, count)
	for i := range count {
		topic := "regular"
		if i < count/5 {
			topic = "new-topic"
		}
		out = append(out, answer{topic: topic, good: i >= bad})
	}
	return out
}

func quality(data []answer, topic string) (good, count int) {
	for _, a := range data {
		if topic != "" && a.topic != topic {
			continue
		}
		count++
		if a.good {
			good++
		}
	}
	return good, count
}

func inCanary(user int) bool {
	return user%10 == 0
}

func routes(enabled *atomic.Bool, user int) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /help", func(w http.ResponseWriter, _ *http.Request) {
		text := "открой проверенный источник"
		if enabled.Load() && inCanary(user) {
			text = "ответ с цитатой"
		}
		if _, err := io.WriteString(w, text); err != nil {
			log.Print("response interrupted")
		}
	})
	return mux
}

func response(h http.Handler) string {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/help", nil))
	return w.Body.String()
}

func run(project string) error {
	count, baselineBad, fixedBad := 200, 28, 9
	if project == "investor" {
		count, baselineBad, fixedBad = 100, 15, 4
	} else if project != "marketplace" {
		return errors.New("unknown project")
	}
	goodBefore, total := quality(shadow(count, baselineBad), "")
	fmt.Printf("shadow baseline=%d/%d visible=0\n", goodBefore, total)
	goodAfter, total := quality(shadow(count, fixedBad), "")
	fmt.Printf("shadow fixed=%d/%d visible=0\n", goodAfter, total)
	allowed := goodAfter*100 >= total*90
	if !allowed || goodBefore*100 >= total*90 {
		return errors.New("unexpected shadow result")
	}
	var enabled atomic.Bool
	page := routes(&enabled, 10)
	fmt.Printf("before enable: %q\n", response(page))
	enabled.Store(allowed)
	var canary, control, canaryContacts, controlContacts int
	for id := range total {
		if inCanary(id) {
			canary++
			if canary%5 == 0 {
				canaryContacts++
			}
		} else {
			control++
			if control%10 < 3 {
				controlContacts++
			}
		}
	}
	fmt.Printf("canary users=%d/%d support=%d/%d control=%d/%d\n",
		canary, total, canaryContacts, canary, controlContacts, control)
	fmt.Printf("canary route: %q\n", response(page))
	segmentGood, segmentTotal := quality(shadow(count, count/10), "new-topic")
	fmt.Printf("post-release new-topic=%d/%d\n", segmentGood, segmentTotal)
	if segmentGood*100 < segmentTotal*80 {
		enabled.Store(false)
	}
	got := response(page)
	fmt.Printf("after stop: %q\n", got)
	if enabled.Load() || got != "открой проверенный источник" {
		return errors.New("kill switch did not restore fallback")
	}
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai19 marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
