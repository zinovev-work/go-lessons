package sagacheck

import (
	"errors"
	"reflect"
	"testing"
)

func TestSagaDeclineCompensationIdempotencyAndLostPayReply(t *testing.T) {
	// 1. Reserve O7 (4 of 10) -> lost Reserve reply replay -> Pay declined -> CompensateRelease twice!
	sys := NewSagaSystem(10)
	if err := sys.Reserve("O7", 4); err != nil {
		t.Fatal(err)
	}
	// Replay Reserve due to lost response: free stays 6.
	if err := sys.Reserve("O7", 4); err != nil {
		t.Fatal(err)
	}
	free, _, _ := sys.State("O7")
	if free != 6 {
		t.Fatalf("expected free=6 after idempotent reserve replay, got %d", free)
	}

	_ = sys.Pay("O7", false, false)
	if err := sys.CompensateRelease("O7"); err != nil {
		t.Fatal(err)
	}
	// Second compensation delivery (after restart/duplicate message) must NOT inflate free above 10!
	if err := sys.CompensateRelease("O7"); err != nil {
		t.Fatal(err)
	}
	free, hold, hist := sys.State("O7")
	wantHist := []string{"reserve_requested", "reserved", "release_requested", "cancelled"}
	if free != 10 || hold.State != "released" || !reflect.DeepEqual(hist, wantHist) {
		t.Fatalf("unexpected saga result: free=%d hold=%+v hist=%v", free, hold, hist)
	}

	// 2. Payment committed but HTTP reply lost -> ResolvePayment keeps hold and blocks late CompensateRelease!
	paidSys := NewSagaSystem(10)
	if err := paidSys.Reserve("O8", 4); err != nil {
		t.Fatal(err)
	}
	if err := paidSys.Pay("O8", true, true); err == nil {
		t.Fatal("expected simulated lost reply error")
	}
	if err := paidSys.ResolvePayment("O8"); err != nil {
		t.Fatal(err)
	}
	if err := paidSys.CompensateRelease("O8"); !errors.Is(err, ErrAlreadyPaid) {
		t.Fatalf("expected ErrAlreadyPaid blocking compensation on paid order, got %v", err)
	}
	pFree, pHold, _ := paidSys.State("O8")
	if pFree != 6 || pHold.State != "reserved" {
		t.Fatalf("expected paid hold intact: free=%d hold=%+v", pFree, pHold)
	}
	t.Logf("verified: cancelled_free=%d paid_free=%d paid_hold=%s", free, pFree, pHold.State)
}
