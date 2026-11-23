package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOrderErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body, auth string
		status           int
		code             string
		calls            int
	}{
		{"broken", "{", "Bearer demo", 400, "invalid_json", 0},
		{"empty", "", "Bearer demo", 400, "invalid_json", 0},
		{"zero", `{"sku":"A","quantity":0}`, "Bearer demo", 422, "invalid_order", 0},
		{"taken", `{"sku":"A","quantity":1}`, "Bearer demo", 409, "unavailable", 1},
		{"no_session", "{", "", 401, "session_required", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			h := orderHandler(func(context.Context, orderInput) (int64, error) {
				calls++
				return 0, sql.ErrNoRows
			})
			r := httptest.NewRequest("POST", "/orders", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", tc.auth)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			res := w.Result()
			defer res.Body.Close()
			var msg struct{ Code string }
			if err := json.Unmarshal(w.Body.Bytes(), &msg); err != nil {
				t.Fatal(err)
			}
			typ := res.Header.Get("Content-Type")
			t.Log(res.StatusCode, typ, msg.Code, calls)
			if res.StatusCode != tc.status || typ != "application/json" || msg.Code != tc.code || calls != tc.calls {
				t.Fail()
			}
			if tc.status == 401 && res.Header.Get("WWW-Authenticate") != "Bearer" {
				t.Error("нет вызова Bearer")
			}
		})
	}
}
