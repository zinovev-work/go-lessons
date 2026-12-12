package kafkarecover

import (
	"errors"
	"testing"
)

func TestQuarantineDeferredAndReplay(t *testing.T) {
	s := NewState()

	// 1. O1:v1 succeeds in DB, crash before offset commit, then replayed idempotently.
	m0 := Message{Offset: 0, Key: "O1", Raw: []byte(`{"owner":"O1","version":1,"amount":5}`)}
	out, err := s.Process(m0, false)
	if err != nil || out != "applied" || s.committed != 0 {
		t.Fatalf("step 1a: out=%s committed=%d err=%v", out, s.committed, err)
	}
	out, err = s.Process(m0, true)
	if err != nil || out != "duplicate" || s.committed != 1 {
		t.Fatalf("step 1b: out=%s committed=%d err=%v", out, s.committed, err)
	}

	// 2. O1:v2 is poisoned (string "?"), routed to quarantine without blocking the partition.
	m1 := Message{Offset: 1, Key: "O1", Raw: []byte(`{"owner":"O1","version":2,"amount":"?"}`)}
	out, err = s.Process(m1, true)
	if err != nil || out != "quarantine" || len(s.quarantine) != 1 {
		t.Fatalf("step 2: out=%s quarantine=%d err=%v", out, len(s.quarantine), err)
	}

	// 3. O1:v3 arrives while v2 is missing -> buffered as deferred; O2:v1 proceeds independently.
	m2 := Message{Offset: 2, Key: "O1", Raw: []byte(`{"owner":"O1","version":3,"amount":-2}`)}
	out, err = s.Process(m2, true)
	if err != nil || out != "deferred" || s.maxApplied("O1") != 1 {
		t.Fatalf("step 3a: out=%s maxO1=%d err=%v", out, s.maxApplied("O1"), err)
	}
	m3 := Message{Offset: 3, Key: "O2", Raw: []byte(`{"owner":"O2","version":1,"amount":7}`)}
	out, err = s.Process(m3, true)
	if err != nil || out != "applied" || s.maxApplied("O2") != 1 {
		t.Fatalf("step 3b: out=%s maxO2=%d err=%v", out, s.maxApplied("O2"), err)
	}

	// 4. Conflicting duplicate for O1:v1 fails explicitly.
	badDup := Message{Offset: 4, Key: "O1", Raw: []byte(`{"owner":"O1","version":1,"amount":99}`)}
	if _, err := s.Process(badDup, true); !errors.Is(err, ErrConflictingVersion) {
		t.Fatalf("expected ErrConflictingVersion, got %v", err)
	}

	// 5. Repaired O1:v2 arrives -> applies v2 AND drains deferred v3 in sequence!
	repaired := Message{Offset: 5, Key: "O1", Raw: []byte(`{"owner":"O1","version":2,"amount":10}`)}
	out, err = s.Process(repaired, true)
	if err != nil || out != "applied" || s.maxApplied("O1") != 3 {
		t.Fatalf("step 5: out=%s maxO1=%d err=%v", out, s.maxApplied("O1"), err)
	}
	if len(s.pending["O1"]) != 0 {
		t.Fatalf("expected empty pending queue for O1, got %v", s.pending["O1"])
	}
	t.Logf("verified: O1_max_ver=%d O2_max_ver=%d quarantine=%d committed=%d",
		s.maxApplied("O1"), s.maxApplied("O2"), len(s.quarantine), s.committed)
}
