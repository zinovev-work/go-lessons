package model

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
)

func Simulator(replies []Reply) *httptest.Server {
	var calls atomic.Uint64
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var input request
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Messages) == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		i := calls.Add(1) - 1
		if i >= uint64(len(replies)) {
			http.Error(w, "scenario exhausted", http.StatusServiceUnavailable)
			return
		}
		ReplyJSON(w, replies[i])
	}))
}

func ReplyJSON(w http.ResponseWriter, reply Reply) {
	w.Header().Set("Content-Type", "application/json")
	payload := map[string]any{
		"model": reply.Model,
		"usage": reply.Usage,
		"choices": []any{map[string]any{
			"message":       map[string]string{"content": reply.Text},
			"finish_reason": reply.Finish,
		}},
	}
	// A disconnected client can no longer receive an error response.
	_ = json.NewEncoder(w).Encode(payload)
}
