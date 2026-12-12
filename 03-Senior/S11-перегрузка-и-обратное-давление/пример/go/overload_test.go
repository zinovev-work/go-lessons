package overloadlab

import "testing"

func TestRetryAmplificationAdmissionAndRecovery(t *testing.T) {
	// 1. Nested retries amplify 20 intentions to 20*27=540 calls during outage (+20 recovery +1 invalid = 561).
	nestedCalls, nested429, nestedApplied, nestedDelta := RunWave(PolicyNested, 20)
	if nestedCalls != 561 || nested429 != 0 || nestedApplied != 20 || nestedDelta != -40 {
		t.Fatalf("unexpected nested metrics: calls=%d 429=%d applied=%d delta=%d",
			nestedCalls, nested429, nestedApplied, nestedDelta)
	}

	// 2. Single retry layer reduces outage calls to 20*3=60 (+20 recovery +1 invalid = 81).
	singleCalls, single429, singleApplied, singleDelta := RunWave(PolicySingle, 20)
	if singleCalls != 81 || single429 != 0 || singleApplied != 20 || singleDelta != -40 {
		t.Fatalf("unexpected single metrics: calls=%d 429=%d applied=%d delta=%d",
			singleCalls, single429, singleApplied, singleDelta)
	}

	// 3. Admission limit=4 + single retry caps outage calls to 4*3=12 and rejects 16 immediately with 429.
	limCalls, lim429, limApplied, limDelta := RunWave(PolicyLimited, 20)
	if limCalls != 33 || lim429 != 16 || limApplied != 20 || limDelta != -40 {
		t.Fatalf("unexpected limited metrics: calls=%d 429=%d applied=%d delta=%d",
			limCalls, lim429, limApplied, limDelta)
	}

	// 4. Permanent 400 Bad Request must trigger exactly 1 downstream call even under (3,3,3).
	ds := NewDownstream(4)
	if st := Call(ds, "invalid", -2, []int{3, 3, 3}); st != 400 || ds.Calls.Load() != 1 {
		t.Fatalf("400 must not be retried: status=%d calls=%d", st, ds.Calls.Load())
	}
	t.Logf("verified: nested=%d single=%d limited=%d(429=%d) records=%d delta=%d",
		nestedCalls, singleCalls, limCalls, lim429, limApplied, limDelta)
}
