package access

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImportPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, session, id, csrf string
		size, status            int
	}{
		{"свой", "first", "P1", "demo-form", 64, 204},
		{"чужой", "second", "P1", "second-form", 64, 403},
		{"без входа", "", "P1", "", 64, 401},
		{"без подтверждения", "first", "P1", "", 64, 403},
		{"лишний байт", "first", "P1", "demo-form", 65, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			var logs bytes.Buffer
			sessions := map[string]Session{"first": {"A", "demo-form"}, "second": {"B", "second-form"}}
			resolve := func(r *http.Request) (Session, bool) {
				cookie, err := r.Cookie("sid")
				if err != nil {
					return Session{}, false
				}
				s, ok := sessions[cookie.Value]
				return s, ok
			}
			owners := map[string]string{"P1": "A", "P2": "B"}
			handler := Import(resolve, func(id string) string { return owners[id] }, func(id string, body []byte) error {
				calls++
				if id != tc.id || len(body) != tc.size {
					t.Fatal(id, len(body))
				}
				return nil
			}, slog.New(slog.NewJSONHandler(&logs, nil)))
			req := httptest.NewRequest("POST", "/accounts/"+tc.id+"/imports", strings.NewReader(strings.Repeat("x", tc.size)))
			req.ContentLength = -1
			req.AddCookie(&http.Cookie{Name: "sid", Value: tc.session})
			req.Header.Set("X-CSRF-Token", tc.csrf)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.status || (calls == 1) != (tc.status == 204) || calls > 1 {
				t.Fatal(response.Code, calls)
			}
			for _, secret := range []string{"xxxxx", "demo-form", "second-form", "first", "second"} {
				if strings.Contains(logs.String(), secret) {
					t.Fatal("лишние данные в журнале")
				}
			}
			t.Log(response.Code, calls)
		})
	}
}
