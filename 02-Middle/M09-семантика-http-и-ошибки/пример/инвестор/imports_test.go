package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImportErrors(t *testing.T) {
	const good = `{"key":"k7","file":"feb.csv","version":1}`
	for _, tc := range []struct {
		name, auth, path, body string
		limited, broken        bool
		status                 int
		code                   string
	}{
		{"syntax", "demo", "P1", "{", false, false, 400, "invalid_json"},
		{"session", "", "P1", "{", false, false, 401, "session_required"},
		{"role", "reader", "P1", good, false, false, 403, "read_only"},
		{"unknown", "demo", "P9", good, false, false, 404, "portfolio_not_found"},
		{"stale", "demo", "P1", strings.Replace(good, ":1", ":2", 1), false, false, 409, "version_conflict"},
		{"field", "demo", "P1", "{}", false, false, 422, "invalid_manifest"},
		{"busy", "demo", "P1", good, true, false, 429, "rate_limit"},
		{"storage", "demo", "P1", good, false, true, 503, "storage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			save := memoryReceipts()
			if tc.broken {
				save = func(manifest) (int, error) { return 0, errors.New("тестовый сбой диска") }
			}
			mux := http.NewServeMux()
			mux.HandleFunc("POST /portfolios/{id}/imports", imports(initial(), func() bool { return !tc.limited }, save))
			r := httptest.NewRequest("POST", "/portfolios/"+tc.path+"/imports", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			if tc.auth != "" {
				r.Header.Set("Authorization", "Bearer "+tc.auth)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			res := w.Result()
			defer res.Body.Close()
			var msg struct{ Code string }
			if err := json.Unmarshal(w.Body.Bytes(), &msg); err != nil {
				t.Fatal(err)
			}
			typ := res.Header.Get("Content-Type")
			t.Log(res.StatusCode, typ, msg.Code)
			if res.StatusCode != tc.status || typ != "application/json" || msg.Code != tc.code {
				t.Fail()
			}
			if tc.status == 429 && res.Header.Get("Retry-After") != "1" {
				t.Error("нет интервала")
			}
			if tc.status == 401 && res.Header.Get("WWW-Authenticate") != "Bearer" {
				t.Error("нет схемы")
			}
		})
	}
}

func TestReceipt(t *testing.T) {
	save := memoryReceipts()
	in := manifest{"k7", "feb.csv", 1}
	for i := 0; i < 2; i++ {
		id, err := save(in)
		if id != 1 || err != nil {
			t.Fatal(id, err)
		}
	}
	in.File = "march.csv"
	if _, err := save(in); !errors.Is(err, errChanged) {
		t.Fatal(err)
	}
}

func TestImportRepeat(t *testing.T) {
	d := initial()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /portfolios/{id}/imports", imports(d, func() bool { return true }, memoryReceipts()))
	for _, tc := range []struct {
		file   string
		status int
		body   string
	}{
		{"feb.csv", 200, `{"job_id":1}`}, {"feb.csv", 200, `{"job_id":1}`}, {"other.csv", 409, `{"code":"key_conflict"}`},
	} {
		r := httptest.NewRequest("POST", "/portfolios/P1/imports", strings.NewReader(`{"version":1,"key":"k7","file":"`+tc.file+`"}`))
		r.Header.Set("Authorization", "Bearer demo")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		res := w.Result()
		res.Body.Close()
		body := strings.TrimSpace(w.Body.String())
		t.Log(res.StatusCode, res.Header.Get("Content-Type"), body)
		if res.StatusCode != tc.status || res.Header.Get("Content-Type") != "application/json" || body != tc.body {
			t.Fail()
		}
	}
	if d.items["P1"].Cash != 51927 || d.items["P1"].AAA != 5 {
		t.Fatal(d.items["P1"])
	}
}
