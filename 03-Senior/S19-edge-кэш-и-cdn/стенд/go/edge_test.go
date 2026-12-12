package edgecache

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func getThrough(h http.Handler, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestEdgeCacheStaticPersonalIsolationAndExpiry(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_700_000_000, 0)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(d)
	}

	origin := NewOrigin()
	edge := NewEdgeProxy(origin, clock)

	// 1. Versioned static CSS is cached publicly -> 2 requests, 1 origin hit.
	r1 := getThrough(edge, "/style.v1.css", nil)
	r2 := getThrough(edge, "/style.v1.css", nil)
	if r1.Header().Get("X-Cache") != "MISS" || r2.Header().Get("X-Cache") != "HIT" || origin.Hits["/style.v1.css"] != 1 {
		t.Fatalf("static caching failed: r1=%s r2=%s hits=%d",
			r1.Header().Get("X-Cache"), r2.Header().Get("X-Cache"), origin.Hits["/style.v1.css"])
	}

	// 2. Private /orders/me is never shared between sessions A and B.
	ra := getThrough(edge, "/orders/me", map[string]string{"X-Demo-Session": "A"})
	rb := getThrough(edge, "/orders/me", map[string]string{"X-Demo-Session": "B"})
	if ra.Body.String() != "order O7" || rb.Body.String() != "order O8" || origin.Hits["/orders/me"] != 2 {
		t.Fatalf("session isolation failed: A=%q B=%q hits=%d", ra.Body.String(), rb.Body.String(), origin.Hits["/orders/me"])
	}

	// 3. Stale-while-TTL vs expiry vs origin outage (503).
	p1 := getThrough(edge, "/public/stock", nil)
	origin.mu.Lock()
	origin.PublicBody = `{"version":2,"value":0}`
	origin.mu.Unlock()
	p2 := getThrough(edge, "/public/stock", nil) // still within 60s TTL -> serves v1 HIT
	if p1.Body.String() != `{"version":1,"value":10}` || p2.Body.String() != `{"version":1,"value":10}` {
		t.Fatalf("expected TTL hit on v1, got p1=%s p2=%s", p1.Body.String(), p2.Body.String())
	}

	advance(61 * time.Second)
	p3 := getThrough(edge, "/public/stock", nil) // expired -> refreshes to v2
	if p3.Body.String() != `{"version":2,"value":0}` || p3.Header().Get("X-Cache") != "MISS" {
		t.Fatalf("expected v2 after expiry, got %s cache=%s", p3.Body.String(), p3.Header().Get("X-Cache"))
	}

	advance(61 * time.Second)
	origin.mu.Lock()
	origin.Down = true
	origin.mu.Unlock()
	p4 := getThrough(edge, "/public/stock", nil)
	if p4.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on expired outage, got %d", p4.Code)
	}
	t.Logf("verified: css_hits=%d me_hits=%d outage_status=%d",
		origin.Hits["/style.v1.css"], origin.Hits["/orders/me"], p4.Code)
}
