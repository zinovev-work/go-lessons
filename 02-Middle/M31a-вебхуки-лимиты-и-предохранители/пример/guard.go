package webhookguard

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

var (
	ErrBadSignature  = errors.New("неверная подпись вебхука")
	ErrReplayWindow  = errors.New("метка времени вебхука вышла за окно допуска")
	ErrCircuitOpen   = errors.New("предохранитель открыт, вызов отклонён локально")
	ErrHalfOpenBusy  = errors.New("пробный запрос предохранителя уже выполняется")
)

// SignWebhook computes HMAC-SHA256 over "<unix_ts>.<body>" and returns "sha256=<hex>".
func SignWebhook(secret, body []byte, ts time.Time) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strconv.FormatInt(ts.Unix(), 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// VerifyWebhook checks replay timestamp freshness first, then compares HMAC in constant time.
func VerifyWebhook(secret, body []byte, tsHeader, sigHeader string, now time.Time, maxSkew time.Duration) error {
	sec, err := strconv.ParseInt(tsHeader, 10, 64)
	if err != nil {
		return ErrReplayWindow
	}
	ts := time.Unix(sec, 0)
	diff := now.Sub(ts)
	if diff < 0 {
		diff = -diff
	}
	if diff > maxSkew {
		return ErrReplayWindow
	}
	const prefix = "sha256="
	if len(sigHeader) <= len(prefix) || sigHeader[:len(prefix)] != prefix {
		return ErrBadSignature
	}
	gotMAC, err := hex.DecodeString(sigHeader[len(prefix):])
	if err != nil {
		return ErrBadSignature
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(tsHeader))
	mac.Write([]byte("."))
	mac.Write(body)
	expectedMAC := mac.Sum(nil)
	if !hmac.Equal(gotMAC, expectedMAC) {
		return ErrBadSignature
	}
	return nil
}

type bucketEntry struct {
	lim      *rate.Limiter
	lastSeen time.Time
}

// KeyLimiter enforces per-key token bucket limits and supports idle key eviction.
type KeyLimiter struct {
	mu      sync.Mutex
	rate    rate.Limit
	burst   int
	entries map[string]*bucketEntry
}

// NewKeyLimiter creates a per-key limiter (e.g., 2 req/s, burst 3).
func NewKeyLimiter(r rate.Limit, burst int) *KeyLimiter {
	return &KeyLimiter{
		rate:    r,
		burst:   burst,
		entries: make(map[string]*bucketEntry),
	}
}

// Allow reports whether one event for key may happen at now.
func (k *KeyLimiter) Allow(key string, now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	e, ok := k.entries[key]
	if !ok {
		e = &bucketEntry{lim: rate.NewLimiter(k.rate, k.burst)}
		k.entries[key] = e
	}
	e.lastSeen = now
	return e.lim.AllowN(now, 1)
}

// EvictIdle deletes keys that have not been seen for longer than ttl.
func (k *KeyLimiter) EvictIdle(ttl time.Duration, now time.Time) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	removed := 0
	for key, e := range k.entries {
		if now.Sub(e.lastSeen) > ttl {
			delete(k.entries, key)
			removed++
		}
	}
	return removed
}

type CBState int

const (
	StateClosed CBState = iota
	StateOpen
	StateHalfOpen
)

func (s CBState) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half-open"
	default:
		return fmt.Sprintf("state(%d)", int(s))
	}
}

// CircuitBreaker isolates downstream failures with Closed -> Open -> HalfOpen transitions.
type CircuitBreaker struct {
	mu          sync.Mutex
	state       CBState
	failures    int
	threshold   int
	openTimeout time.Duration
	openedAt    time.Time
	probing     bool
	nowFn       func() time.Time
}

// NewCircuitBreaker opens after threshold consecutive failures and allows a probe after openTimeout.
func NewCircuitBreaker(threshold int, openTimeout time.Duration, nowFn func() time.Time) *CircuitBreaker {
	return &CircuitBreaker{
		state:       StateClosed,
		threshold:   threshold,
		openTimeout: openTimeout,
		nowFn:       nowFn,
	}
}

// State returns the current breaker state, accounting for elapsed cooldown.
func (cb *CircuitBreaker) State() CBState {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if cb.state == StateOpen && cb.nowFn().Sub(cb.openedAt) >= cb.openTimeout {
		return StateHalfOpen
	}
	return cb.state
}

// Execute runs fn if allowed by the breaker and updates state from its error result.
func (cb *CircuitBreaker) Execute(fn func() error) error {
	cb.mu.Lock()
	now := cb.nowFn()
	switch cb.state {
	case StateOpen:
		if now.Sub(cb.openedAt) < cb.openTimeout {
			cb.mu.Unlock()
			return ErrCircuitOpen
		}
		cb.state = StateHalfOpen
		cb.probing = false
		fallthrough
	case StateHalfOpen:
		if cb.probing {
			cb.mu.Unlock()
			return ErrHalfOpenBusy
		}
		cb.probing = true
	}
	cb.mu.Unlock()

	err := fn()

	cb.mu.Lock()
	defer cb.mu.Unlock()
	if cb.state == StateHalfOpen {
		cb.probing = false
	}
	if err != nil {
		cb.failures++
		if cb.state == StateHalfOpen || cb.failures >= cb.threshold {
			cb.state = StateOpen
			cb.openedAt = cb.nowFn()
		}
		return err
	}
	cb.failures = 0
	cb.state = StateClosed
	return nil
}
