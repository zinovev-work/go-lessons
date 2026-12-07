package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const demoPage = `<!doctype html><html lang="ru"><meta charset="utf-8">
<title>Поток пояснения</title>
<button id="start">Начать</button>
<button id="stop">Остановить</button>
<output id="result" aria-live="polite"></output>
<script>
let source;
const result = document.querySelector('#result');
document.querySelector('#start').onclick = () => {
  source?.close();
  result.textContent = '';
  source = new EventSource('/explain');
  source.onmessage = ({data}) => { result.textContent += data + ' '; };
  source.addEventListener('done', () => source.close());
  source.onerror = () => source.close();
};
document.querySelector('#stop').onclick = () => source?.close();
</script></html>`

func stream(budget time.Duration, words [2]string, outcome func(string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), budget)
		defer cancel()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		flush := http.NewResponseController(w).Flush

		for i, word := range words {
			if i > 0 {
				if err := pause(ctx, 350*time.Millisecond); err != nil {
					outcome("stopped")
					return
				}
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", word); err != nil {
				outcome("stopped")
				return
			}
			if err := flush(); err != nil {
				outcome("stopped")
				return
			}
		}
		if _, err := fmt.Fprint(w, "event: done\ndata: end\n\n"); err != nil {
			outcome("stopped")
			return
		}
		outcome("complete")
	})
}

func readStream(ctx context.Context, client *http.Client, endpoint string, early bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	scanner := bufio.NewScanner(res.Body)
	var first string
	var done bool
	for scanner.Scan() {
		switch line := scanner.Text(); {
		case strings.HasPrefix(line, "data: ") && first == "":
			first = strings.TrimPrefix(line, "data: ")
			fmt.Printf("first=%q\n", first)
			if early {
				cancel()
				return nil
			}
		case line == "event: done":
			done = true
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if first == "" || !done {
		return errors.New("stream did not deliver the first and final events")
	}
	fmt.Println("end=received")
	return nil
}

func serve(budget time.Duration, words [2]string) error {
	mux := http.NewServeMux()
	mux.Handle("GET /explain", stream(budget, words, func(status string) {
		fmt.Println("generation=" + status)
	}))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, err := io.WriteString(w, demoPage); err != nil {
			fmt.Println("browser connection closed")
		}
	})
	server := &http.Server{Addr: "127.0.0.1:8040", Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	fmt.Println("http://127.0.0.1:8040")
	return server.ListenAndServe()
}
