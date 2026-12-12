package ssefeed

import (
	"errors"
	"testing"
)

func TestSlowReaderBoundedQueueAndReconnectSnapshot(t *testing.T) {
	feed := NewBoundedFeed(4, 32, Frame{Version: 1, Amount: 10})

	// Publish 600 updates rapidly; slow consumer only drains occasionally.
	consumed := 0
	for v := int64(2); v <= 601; v++ {
		feed.Publish(Frame{Version: v, Amount: 10 - (v % 10)})
		if v%10 == 0 {
			if _, ok := feed.DrainOne(); ok {
				consumed++
			}
		}
	}
	if feed.Peak() != 4 {
		t.Fatalf("expected bounded queue peak=4, got %d", feed.Peak())
	}

	// Reconnect from stale Last-Event-ID=1 (trimmed from 32-item journal) triggers ErrSnapshotRequired -> /snapshot.
	if _, err := feed.ReplayFrom(1); !errors.Is(err, ErrSnapshotRequired) {
		t.Fatalf("expected ErrSnapshotRequired for stale Last-Event-ID, got %v", err)
	}
	snap := feed.Snapshot()
	if snap.Version != 601 {
		t.Fatalf("expected snapshot v601, got %+v", snap)
	}

	// Reconnect within retained window (v599) catches up exactly to v600 and v601.
	tail, err := feed.ReplayFrom(599)
	if err != nil || len(tail) != 2 || tail[0].Version != 600 || tail[1].Version != 601 {
		t.Fatalf("unexpected replay tail: %+v err=%v", tail, err)
	}
	t.Logf("verified: peak=%d consumed=%d snapshot_v=%d replay_len=%d",
		feed.Peak(), consumed, snap.Version, len(tail))
}
