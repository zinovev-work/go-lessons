package outboxinbox

import "testing"

func TestOutboxRelayCrashAndIdempotentInbox(t *testing.T) {
	src := NewSourceDB()
	broker := &Broker{}
	sink := NewSinkDB(map[string]int64{"A": 5})

	// 1. Order O7 + outbox event e7 committed atomically.
	src.CreateOrderTx(Event{ID: "e7", OrderID: "O7", Owner: "A", Delta: -2})

	// 2. Relay publishes e7 to broker and crashes before MarkSent.
	if err := RelayOnce(src, broker, true); err == nil {
		t.Fatal("expected relay crash error")
	}

	// 3. Restarted relay claims unsent e7 and publishes it again -> 2 broker deliveries.
	if err := RelayOnce(src, broker, false); err != nil {
		t.Fatalf("unexpected relay error on recovery: %v", err)
	}
	msgs := broker.Snapshot()
	if len(msgs) != 2 {
		t.Fatalf("expected 2 broker deliveries after crash-before-mark, got %d", len(msgs))
	}

	// 4. Consumer applies both deliveries through inbox -> balance stays 3 (not 1!).
	appliedCount := 0
	for _, m := range msgs {
		applied, err := sink.ApplyTx(m)
		if err != nil {
			t.Fatal(err)
		}
		if applied {
			appliedCount++
		}
	}
	if appliedCount != 1 || sink.Balance("A") != 3 {
		t.Fatalf("expected 1 effect and balance 3, got applied=%d balance=%d", appliedCount, sink.Balance("A"))
	}
	t.Logf("verified: deliveries=%d applied=%d balance_A=%d", len(msgs), appliedCount, sink.Balance("A"))
}
