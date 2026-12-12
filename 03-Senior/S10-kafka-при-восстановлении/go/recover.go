package kafkarecover

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// ErrConflictingVersion signals that the same (owner, version) carried a different value.
var ErrConflictingVersion = errors.New("конфликт версии события")

// Message simulates a Kafka record with explicit offset and raw JSON payload.
type Message struct {
	Offset int64
	Key    string
	Raw    []byte
}

type payload struct {
	Owner   string `json:"owner"`
	Version int64  `json:"version"`
	Amount  any    `json:"amount"`
}

// QuarantineItem holds a poison record + failure reason so the partition is not blocked.
type QuarantineItem struct {
	Owner   string
	Version int64
	Raw     string
	Reason  string
}

// State tracks applied effects, out-of-order deferred versions, and quarantined poison messages.
type State struct {
	mu         sync.Mutex
	effects    map[string]map[int64]int64
	pending    map[string]map[int64]int64
	quarantine map[string]QuarantineItem
	committed  int64
}

// NewState initializes an empty recovery state store.
func NewState() *State {
	return &State{
		effects:    make(map[string]map[int64]int64),
		pending:    make(map[string]map[int64]int64),
		quarantine: make(map[string]QuarantineItem),
	}
}

func keyVer(owner string, ver int64) string {
	return fmt.Sprintf("%s:%d", owner, ver)
}

func parseExactInt64(v any) (int64, bool) {
	// json.Unmarshal decodes numbers into float64; reject booleans, strings, nil, and non-integers.
	f, ok := v.(float64)
	if !ok {
		return 0, false
	}
	i := int64(f)
	if float64(i) != f {
		return 0, false
	}
	return i, true
}

func (s *State) maxApplied(owner string) int64 {
	var m int64
	for v := range s.effects[owner] {
		if v > m {
			m = v
		}
	}
	return m
}

// Process applies a message transactionally: valid next version -> apply (and drain pending),
// gap -> defer to pending, broken contract -> quarantine/DLQ, conflicting payload -> fail before commit.
func (s *State) Process(msg Message, commitOffset bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var p payload
	if err := json.Unmarshal(msg.Raw, &p); err != nil || p.Owner == "" || p.Version <= 0 {
		kv := keyVer(msg.Key, msg.Offset)
		s.quarantine[kv] = QuarantineItem{Owner: msg.Key, Raw: string(msg.Raw), Reason: "invalid_json"}
		if commitOffset {
			s.committed = msg.Offset + 1
		}
		return "quarantine", nil
	}
	if msg.Key != "" && p.Owner != msg.Key {
		return "", fmt.Errorf("wrong partition key %q != %q", msg.Key, p.Owner)
	}

	amt, ok := parseExactInt64(p.Amount)
	if !ok {
		kv := keyVer(p.Owner, p.Version)
		if prev, exists := s.quarantine[kv]; exists && prev.Raw != string(msg.Raw) {
			return "", ErrConflictingVersion
		}
		s.quarantine[kv] = QuarantineItem{
			Owner:   p.Owner,
			Version: p.Version,
			Raw:     string(msg.Raw),
			Reason:  "invalid_amount",
		}
		if commitOffset {
			s.committed = msg.Offset + 1
		}
		return "quarantine", nil
	}

	if s.effects[p.Owner] == nil {
		s.effects[p.Owner] = make(map[int64]int64)
	}
	if prev, exists := s.effects[p.Owner][p.Version]; exists {
		if prev != amt {
			return "", ErrConflictingVersion
		}
		if commitOffset {
			s.committed = msg.Offset + 1
		}
		return "duplicate", nil
	}

	last := s.maxApplied(p.Owner)
	var outcome string
	if p.Version != last+1 {
		if s.pending[p.Owner] == nil {
			s.pending[p.Owner] = make(map[int64]int64)
		}
		if prev, exists := s.pending[p.Owner][p.Version]; exists && prev != amt {
			return "", ErrConflictingVersion
		}
		s.pending[p.Owner][p.Version] = amt
		outcome = "deferred"
	} else {
		s.effects[p.Owner][p.Version] = amt
		delete(s.pending[p.Owner], p.Version)
		// Replay contiguous deferred versions unlocked by this version.
		for next := p.Version + 1; ; next++ {
			queued, has := s.pending[p.Owner][next]
			if !has {
				break
			}
			s.effects[p.Owner][next] = queued
			delete(s.pending[p.Owner], next)
		}
		outcome = "applied"
	}

	if commitOffset {
		s.committed = msg.Offset + 1
	}
	return outcome, nil
}
