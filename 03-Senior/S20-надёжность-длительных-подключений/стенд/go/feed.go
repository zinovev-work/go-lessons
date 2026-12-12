package ssefeed

import (
	"errors"
	"sync"
)

var ErrSnapshotRequired = errors.New("история ушла за окно буфера, нужен /snapshot")

type Frame struct {
	Version int64
	Amount  int64
}

// BoundedFeed holds a drop-oldest queue of capacity cap (e.g., 4) of absolute state snapshots,
// plus a bounded replay journal so reconnecting clients either catch up or fall back to /snapshot.
type BoundedFeed struct {
	mu      sync.Mutex
	cap     int
	pending []Frame
	peak    int
	journal []Frame
	maxKeep int
}

func NewBoundedFeed(queueCap, maxJournal int, initial Frame) *BoundedFeed {
	return &BoundedFeed{
		cap:     queueCap,
		maxKeep: maxJournal,
		journal: []Frame{initial},
	}
}

// Publish records an authoritative state change and pushes an absolute snapshot frame.
// If the subscriber queue is full (slow reader), the oldest pending frame is dropped cleanly.
func (f *BoundedFeed) Publish(fr Frame) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.journal = append(f.journal, fr)
	if f.maxKeep > 0 && len(f.journal) > f.maxKeep {
		f.journal = f.journal[len(f.journal)-f.maxKeep:]
	}

	if len(f.pending) >= f.cap {
		// Drop oldest unconsumed frame so bounded memory holds while newest absolute value wins.
		copy(f.pending, f.pending[1:])
		f.pending = f.pending[:f.cap-1]
	}
	f.pending = append(f.pending, fr)
	if len(f.pending) > f.peak {
		f.peak = len(f.pending)
	}
}

// DrainOne delivers the next queued snapshot (simulating a slow consumer that coalesces skipped updates).
func (f *BoundedFeed) DrainOne() (Frame, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.pending) == 0 {
		return Frame{}, false
	}
	fr := f.pending[0]
	f.pending = f.pending[1:]
	return fr, true
}

// Snapshot returns the latest authoritative state from /snapshot.
func (f *BoundedFeed) Snapshot() Frame {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.journal[len(f.journal)-1]
}

// ReplayFrom implements Last-Event-ID recovery; returns ErrSnapshotRequired if old history was trimmed.
func (f *BoundedFeed) ReplayFrom(lastVersion int64) ([]Frame, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	earliest := f.journal[0].Version
	if lastVersion < earliest-1 {
		return nil, ErrSnapshotRequired
	}
	var out []Frame
	for _, fr := range f.journal {
		if fr.Version > lastVersion {
			out = append(out, fr)
		}
	}
	return out, nil
}

func (f *BoundedFeed) Peak() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.peak
}
