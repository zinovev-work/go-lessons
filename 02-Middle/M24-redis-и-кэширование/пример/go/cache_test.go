package rediscache

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memRedis struct {
	mu      sync.Mutex
	down    atomic.Bool
	items   map[string]memEntry
	nowFunc func() time.Time
}

type memEntry struct {
	val       string
	expiresAt time.Time
}

func newMemRedis(nowFn func() time.Time) *memRedis {
	return &memRedis{items: make(map[string]memEntry), nowFunc: nowFn}
}

func (m *memRedis) dial(context.Context) (net.Conn, error) {
	if m.down.Load() {
		return nil, errors.New("connection refused")
	}
	client, server := net.Pipe()
	go m.serve(server)
	return client, nil
}

func (m *memRedis) serve(conn net.Conn) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	hdr, err := br.ReadString('\n')
	if err != nil {
		return
	}
	hdr = strings.TrimSuffix(hdr, "\r\n")
	if !strings.HasPrefix(hdr, "*") {
		_, _ = io.WriteString(conn, "-ERR bad array\r\n")
		return
	}
	argc, _ := strconv.Atoi(hdr[1:])
	args := make([]string, 0, argc)
	for range argc {
		lenLine, err := br.ReadString('\n')
		if err != nil {
			return
		}
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(lenLine, "$"), "\r\n"))
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(br, buf); err != nil {
			return
		}
		args = append(args, string(buf[:n]))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.nowFunc()
	switch strings.ToUpper(args[0]) {
	case "GET":
		e, ok := m.items[args[1]]
		if !ok || !e.expiresAt.After(now) {
			delete(m.items, args[1])
			_, _ = io.WriteString(conn, "$-1\r\n")
			return
		}
		_, _ = fmt.Fprintf(conn, "$%d\r\n%s\r\n", len(e.val), e.val)
	case "SET":
		ttlSec, _ := strconv.Atoi(args[4])
		m.items[args[1]] = memEntry{val: args[2], expiresAt: now.Add(time.Duration(ttlSec) * time.Second)}
		_, _ = io.WriteString(conn, "+OK\r\n")
	default:
		_, _ = io.WriteString(conn, "-ERR unsupported\r\n")
	}
}

type fakeSource struct {
	mu     sync.Mutex
	reads  int
	prices map[string]int64
}

func (s *fakeSource) LookupPrice(_ context.Context, sku, currency string) (int64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	v, ok := s.prices[sku+":"+currency]
	return v, ok, nil
}

func TestPriceCacheLifecycle(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(d)
	}

	srv := newMemRedis(clock)
	src := &fakeSource{prices: map[string]int64{"A:RUB": 199, "A:USD": 0}}
	client := NewRESPClient(srv.dial, time.Second)
	cache := NewPriceCache(client, src, 5*time.Second, 2*time.Second, 3*time.Second)

	ctx := context.Background()

	// 1. Cold miss -> DB read -> stored in RESP2 cache.
	r1, err := cache.Read(ctx, "A", "RUB")
	if err != nil || !r1.Found || r1.Price != 199 || r1.Origin != "miss" || src.reads != 1 {
		t.Fatalf("unexpected cold miss: %+v reads=%d err=%v", r1, src.reads, err)
	}

	// 2. DB changes, warm hit stays 199 without touching DB.
	src.mu.Lock()
	src.prices["A:RUB"] = 209
	src.mu.Unlock()
	r2, err := cache.Read(ctx, "A", "RUB")
	if err != nil || !r2.Found || r2.Price != 199 || r2.Origin != "hit" || src.reads != 1 {
		t.Fatalf("unexpected warm hit: %+v reads=%d err=%v", r2, src.reads, err)
	}

	// 3. Known zero price (USD=0) is cached cleanly and distinguished from miss.
	r3, err := cache.Read(ctx, "A", "USD")
	if err != nil || !r3.Found || r3.Price != 0 || r3.Origin != "miss" || src.reads != 2 {
		t.Fatalf("unexpected zero miss: %+v reads=%d err=%v", r3, src.reads, err)
	}
	r4, err := cache.Read(ctx, "A", "USD")
	if err != nil || !r4.Found || r4.Price != 0 || r4.Origin != "hit" || src.reads != 2 {
		t.Fatalf("unexpected zero hit: %+v reads=%d err=%v", r4, src.reads, err)
	}

	// 4. Negative caching for missing SKU: DB queried once, repeated lookup returns negative_hit.
	r5, err := cache.Read(ctx, "Q", "RUB")
	if err != nil || r5.Found || r5.Origin != "miss/absent" || src.reads != 3 {
		t.Fatalf("unexpected absent miss: %+v reads=%d err=%v", r5, src.reads, err)
	}
	r6, err := cache.Read(ctx, "Q", "RUB")
	if err != nil || r6.Found || r6.Origin != "negative_hit" || src.reads != 3 {
		t.Fatalf("unexpected negative hit: %+v reads=%d err=%v", r6, src.reads, err)
	}

	// 5. After TTL expires, fresh DB value (209) is read.
	advance(8 * time.Second)
	r7, err := cache.Read(ctx, "A", "RUB")
	if err != nil || !r7.Found || r7.Price != 209 || r7.Origin != "miss" || src.reads != 4 {
		t.Fatalf("unexpected post-TTL read: %+v reads=%d err=%v", r7, src.reads, err)
	}

	// 6. When Redis goes down, Read falls back to DB gracefully.
	srv.down.Store(true)
	r8, err := cache.Read(ctx, "A", "RUB")
	if err != nil || !r8.Found || r8.Price != 209 || r8.Origin != "unavailable" || src.reads != 5 {
		t.Fatalf("unexpected fallback: %+v reads=%d err=%v", r8, src.reads, err)
	}
	t.Logf("verified: hit/zero/negative_hit/ttl/fallback reads=%d", src.reads)
}
