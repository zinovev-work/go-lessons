package webhookguard

import (
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestWebhookHMACAndReplayWindow(t *testing.T) {
	secret := []byte("whsec_demo_123")
	body := []byte(`{"order_id":"O7","status":"paid"}`)
	now := time.Unix(1_700_000_300, 0)
	ts := now.Add(-60 * time.Second)
	sig := SignWebhook(secret, body, ts)
	tsHeader := strconv.FormatInt(ts.Unix(), 10)

	if err := VerifyWebhook(secret, body, tsHeader, sig, now, 5*time.Minute); err != nil {
		t.Fatalf("valid webhook rejected: %v", err)
	}
	if err := VerifyWebhook(secret, []byte(`{"order_id":"O7","status":"free"}`), tsHeader, sig, now, 5*time.Minute); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered body must fail with ErrBadSignature, got %v", err)
	}
	staleNow := now.Add(10 * time.Minute)
	if err := VerifyWebhook(secret, body, tsHeader, sig, staleNow, 5*time.Minute); !errors.Is(err, ErrReplayWindow) {
		t.Fatalf("stale webhook must fail with ErrReplayWindow, got %v", err)
	}
}

func TestKeyLimiterAndIdleEviction(t *testing.T) {
	lim := NewKeyLimiter(2, 3) // 2 req/s, burst 3
	t0 := time.Unix(1_700_000_000, 0)

	for i := range 3 {
		if !lim.Allow("seller-A", t0) {
			t.Fatalf("burst request %d should succeed", i+1)
		}
	}
	if lim.Allow("seller-A", t0) {
		t.Fatal("4th immediate request must be rejected (429)")
	}
	if !lim.Allow("seller-B", t0) {
		t.Fatal("independent seller-B bucket must stay unaffected")
	}
	if !lim.Allow("seller-A", t0.Add(500*time.Millisecond)) {
		t.Fatal("after 500ms one token should refill")
	}
	removed := lim.EvictIdle(10*time.Minute, t0.Add(15*time.Minute))
	if removed != 2 {
		t.Fatalf("expected 2 idle buckets evicted, got %d", removed)
	}
}

func TestCircuitBreakerTransitions(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cb := NewCircuitBreaker(3, 10*time.Second, func() time.Time { return now })
	upstreamCalls := 0
	upstreamErr := errors.New("503 upstream down")

	// 1. Three consecutive failures open the circuit.
	for range 3 {
		_ = cb.Execute(func() error {
			upstreamCalls++
			return upstreamErr
		})
	}
	if cb.State() != StateOpen || upstreamCalls != 3 {
		t.Fatalf("expected open after 3 failures, got state=%s calls=%d", cb.State(), upstreamCalls)
	}

	// 2. While open, calls fail fast without hitting upstream.
	if err := cb.Execute(func() error {
		upstreamCalls++
		return nil
	}); !errors.Is(err, ErrCircuitOpen) || upstreamCalls != 3 {
		t.Fatalf("expected fail-fast ErrCircuitOpen without upstream call, err=%v calls=%d", err, upstreamCalls)
	}

	// 3. After cooldown, HalfOpen permits a probe; success closes the breaker.
	now = now.Add(10 * time.Second)
	if cb.State() != StateHalfOpen {
		t.Fatalf("expected half-open after cooldown, got %s", cb.State())
	}
	if err := cb.Execute(func() error {
		upstreamCalls++
		return nil
	}); err != nil || cb.State() != StateClosed || upstreamCalls != 4 {
		t.Fatalf("expected closed after successful probe, state=%s calls=%d err=%v", cb.State(), upstreamCalls, err)
	}
	t.Logf("verified: webhook+ratelimit+breaker upstream_calls=%d state=%s", upstreamCalls, cb.State())
}
