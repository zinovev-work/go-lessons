package access

import (
	"crypto/subtle"
	"errors"
	"io"
	"log/slog"
	"net/http"
)

type Session struct{ Owner, CSRF string }

// Import обслуживает изменяющую форму с cookie-сессией.
// resolve находит действующую сессию на сервере, owner читает владельца ресурса.
func Import(resolve func(*http.Request) (Session, bool), owner func(string) string, save func(string, []byte) error, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /accounts/{id}/imports", func(w http.ResponseWriter, r *http.Request) {
		reject := func(code int) { log.Warn("отказ", "route", "import", "status", code); w.WriteHeader(code) }
		s, ok := resolve(r)
		if !ok {
			reject(401)
			return
		}
		id := r.PathValue("id")
		if s.Owner == "" || owner(id) != s.Owner {
			reject(403)
			return
		}
		supplied := r.Header.Get("X-CSRF-Token")
		if s.CSRF == "" || subtle.ConstantTimeCompare([]byte(supplied), []byte(s.CSRF)) != 1 {
			reject(403)
			return
		}
		payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64))
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			reject(413)
			return
		}
		if err != nil {
			reject(400)
			return
		}
		if err := save(id, payload); err != nil {
			reject(500)
			return
		}
		w.WriteHeader(204)
	})
	return mux
}
