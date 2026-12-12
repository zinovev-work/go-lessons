package rediscache

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrMiss signals that the key does not exist in Redis (analogous to redis.Nil).
var ErrMiss = errors.New("cache miss")

// Store is the minimal Redis string cache contract used by the application.
// In production this maps directly to *redis.Client (github.com/redis/go-redis/v9).
type Store interface {
	Get(ctx context.Context, key string) (string, error)
	SetEX(ctx context.Context, key, val string, ttl time.Duration) error
}

// Source reads authoritative prices from the primary database.
type Source interface {
	LookupPrice(ctx context.Context, sku, currency string) (int64, bool, error)
}

// Result describes both the looked-up price and how the request was served.
type Result struct {
	Price  int64
	Found  bool
	Origin string // "hit", "negative_hit", "miss", "miss/absent", "unavailable", "unavailable/absent"
}

// PriceCache implements cache-aside with TTL jitter, negative caching, and DB fallback.
type PriceCache struct {
	store       Store
	src         Source
	baseTTL     time.Duration
	jitter      time.Duration
	negativeTTL time.Duration
}

// NewPriceCache configures a cache-aside reader over Redis and an authoritative Source.
func NewPriceCache(store Store, src Source, baseTTL, jitter, negativeTTL time.Duration) *PriceCache {
	return &PriceCache{
		store:       store,
		src:         src,
		baseTTL:     baseTTL,
		jitter:      jitter,
		negativeTTL: negativeTTL,
	}
}

// Read returns the price for (sku, currency), falling back to Source if Redis is down.
func (c *PriceCache) Read(ctx context.Context, sku, currency string) (Result, error) {
	key := fmt.Sprintf("price:%s:%s", sku, currency)
	origin := "miss"
	if c.store != nil {
		raw, err := c.store.Get(ctx, key)
		switch {
		case err == nil:
			if raw == "absent" {
				return Result{Origin: "negative_hit"}, nil
			}
			amount, parseErr := strconv.ParseInt(raw, 10, 64)
			if parseErr == nil {
				return Result{Price: amount, Found: true, Origin: "hit"}, nil
			}
			origin = "miss"
		case errors.Is(err, ErrMiss):
			origin = "miss"
		default:
			origin = "unavailable"
		}
	} else {
		origin = "unavailable"
	}

	price, ok, err := c.src.LookupPrice(ctx, sku, currency)
	if err != nil {
		return Result{}, err
	}
	if !ok {
		if origin == "miss" && c.negativeTTL > 0 {
			if err := c.store.SetEX(ctx, key, "absent", c.negativeTTL); err != nil {
				return Result{Origin: "unavailable/absent"}, nil
			}
		}
		return Result{Origin: origin + "/absent"}, nil
	}
	if origin == "miss" {
		if err := c.store.SetEX(ctx, key, strconv.FormatInt(price, 10), ttlWithJitter(c.baseTTL, c.jitter)); err != nil {
			origin = "unavailable"
		}
	}
	return Result{Price: price, Found: true, Origin: origin}, nil
}

func ttlWithJitter(base, jitter time.Duration) time.Duration {
	if jitter <= 0 {
		return base
	}
	return base + rand.N(jitter)
}

// RESPClient speaks a minimal RESP2 subset (GET, SET EX) over any net.Conn dialer.
// It keeps zero external dependencies for offline labs while matching real Redis wire framing.
type RESPClient struct {
	mu      sync.Mutex
	dial    func(ctx context.Context) (net.Conn, error)
	timeout time.Duration
}

// NewRESPClient creates a client dialing TCP (or an in-memory net.Pipe in tests).
func NewRESPClient(dial func(ctx context.Context) (net.Conn, error), timeout time.Duration) *RESPClient {
	return &RESPClient{dial: dial, timeout: timeout}
}

func (r *RESPClient) roundTrip(ctx context.Context, args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	conn, err := r.dial(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()

	if r.timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(r.timeout))
	}
	var req strings.Builder
	fmt.Fprintf(&req, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&req, "$%d\r\n%s\r\n", len(a), a)
	}
	if _, err := io.WriteString(conn, req.String()); err != nil {
		return "", err
	}

	br := bufio.NewReader(conn)
	line, err := br.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimSuffix(line, "\r\n")
	switch {
	case strings.HasPrefix(line, "+"):
		return line[1:], nil
	case strings.HasPrefix(line, "-"):
		return "", fmt.Errorf("redis error: %s", line[1:])
	case line == "$-1":
		return "", ErrMiss
	case strings.HasPrefix(line, "$"):
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return "", err
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(br, buf); err != nil {
			return "", err
		}
		return string(buf[:n]), nil
	default:
		return "", fmt.Errorf("unexpected RESP reply: %q", line)
	}
}

// Get fetches a string key, returning ErrMiss on Redis nil reply ($-1).
func (r *RESPClient) Get(ctx context.Context, key string) (string, error) {
	return r.roundTrip(ctx, "GET", key)
}

// SetEX stores a string value with second-resolution expiration.
func (r *RESPClient) SetEX(ctx context.Context, key, val string, ttl time.Duration) error {
	secs := max(1, int(ttl.Seconds()))
	_, err := r.roundTrip(ctx, "SET", key, val, "EX", strconv.Itoa(secs))
	return err
}
