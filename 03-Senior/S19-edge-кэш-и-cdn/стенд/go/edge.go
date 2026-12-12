package edgecache

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Origin struct {
	mu          sync.Mutex
	Hits        map[string]int
	HTMLVersion int
	Assets      map[string]string
	Personal    map[string]string
	PublicBody  string
	Down        bool
}

func NewOrigin() *Origin {
	return &Origin{
		Hits:        make(map[string]int),
		HTMLVersion: 1,
		Assets:      map[string]string{"/style.v1.css": "body {color: navy}"},
		Personal:    map[string]string{"A": "order O7", "B": "order O8"},
		PublicBody:  `{"version":1,"value":10}`,
	}
}

func (o *Origin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Hits[r.URL.Path]++

	var body, policy string
	switch r.URL.Path {
	case "/":
		policy = "private, no-store"
		body = `<link rel="stylesheet" href="/style.v` + strconv.Itoa(o.HTMLVersion) + `.css">`
	case "/orders/me":
		policy = "private, no-store"
		sess := r.Header.Get("X-Demo-Session")
		var ok bool
		body, ok = o.Personal[sess]
		if !ok {
			w.Header().Set("Cache-Control", policy)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	case "/public/stock":
		if o.Down {
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "source unavailable")
			return
		}
		policy = "public, max-age=60"
		body = o.PublicBody
	default:
		if asset, ok := o.Assets[r.URL.Path]; ok {
			policy = "public, max-age=60"
			body = asset
		} else {
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNotFound)
			return
		}
	}

	sum := sha256.Sum256([]byte(body))
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("Cache-Control", policy)
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

type cachedResp struct {
	storedAt time.Time
	status   int
	headers  http.Header
	body     string
}

// EdgeProxy caches only explicitly public cacheable paths while never sharing private responses across sessions.
type EdgeProxy struct {
	mu     sync.Mutex
	origin http.Handler
	cache  map[string]cachedResp
	nowFn  func() time.Time
}

func NewEdgeProxy(origin http.Handler, nowFn func() time.Time) *EdgeProxy {
	return &EdgeProxy{
		origin: origin,
		cache:  make(map[string]cachedResp),
		nowFn:  nowFn,
	}
}

func isPublicCacheable(cc string) bool {
	return strings.Contains(cc, "public") && !strings.Contains(cc, "no-store") && !strings.Contains(cc, "private")
}

func (e *EdgeProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	now := e.nowFn()
	e.mu.Lock()
	entry, ok := e.cache[r.URL.Path]
	e.mu.Unlock()

	if ok && now.Sub(entry.storedAt) < 60*time.Second {
		for k, vals := range entry.headers {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.Header().Set("X-Cache", "HIT")
		w.Header().Set("Age", strconv.Itoa(int(now.Sub(entry.storedAt).Seconds())))
		w.WriteHeader(entry.status)
		_, _ = io.WriteString(w, entry.body)
		return
	}

	rec := httptest.NewRecorder()
	e.origin.ServeHTTP(rec, r)
	res := rec.Result()
	defer res.Body.Close()
	bodyBytes, _ := io.ReadAll(res.Body)
	body := string(bodyBytes)

	if res.StatusCode == http.StatusOK && isPublicCacheable(res.Header.Get("Cache-Control")) {
		e.mu.Lock()
		e.cache[r.URL.Path] = cachedResp{
			storedAt: now,
			status:   res.StatusCode,
			headers:  res.Header.Clone(),
			body:     body,
		}
		e.mu.Unlock()
	}

	for k, vals := range res.Header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.Header().Set("X-Cache", "MISS")
	w.WriteHeader(res.StatusCode)
	_, _ = io.WriteString(w, body)
}
