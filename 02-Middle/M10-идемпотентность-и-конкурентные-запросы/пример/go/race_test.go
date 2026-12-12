package idempotencyrace

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type orderReq struct {
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}

type attemptRecord struct {
	qty     int64
	orderID int64
}

type idempotentAPI struct {
	mu       sync.Mutex
	stock    map[string]int64
	attempts map[string]attemptRecord
	nextID   int64
}

func newIdempotentAPI() *idempotentAPI {
	return &idempotentAPI{
		stock:    map[string]int64{"A": 10, "B": 3},
		attempts: make(map[string]attemptRecord),
		nextID:   1,
	}
}

func (a *idempotentAPI) handleOrder(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	buyer := r.Header.Get("Authorization")
	if key == "" || buyer == "" {
		http.Error(w, "нужен ключ", http.StatusBadRequest)
		return
	}
	var req orderReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Quantity < 1 {
		http.Error(w, "некорректный запрос", http.StatusUnprocessableEntity)
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	attemptKey := buyer + "|" + key
	if prev, ok := a.attempts[attemptKey]; ok {
		if prev.qty != req.Quantity {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"code":"key_conflict"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Location", "/orders/"+string(rune('0'+prev.orderID)))
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]int64{"order_id": prev.orderID})
		return
	}

	if a.stock[req.SKU] < req.Quantity {
		http.Error(w, "недостаточно остатка", http.StatusConflict)
		return
	}
	a.stock[req.SKU] -= req.Quantity
	id := a.nextID
	a.nextID++
	a.attempts[attemptKey] = attemptRecord{qty: req.Quantity, orderID: id}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Location", "/orders/"+string(rune('0'+id)))
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]int64{"order_id": id})
}

func TestConcurrentIdempotencyAndConflict(t *testing.T) {
	api := newIdempotentAPI()

	// Parallel race on identical Idempotency-Key "k8" for SKU "B".
	start := make(chan struct{})
	var wg sync.WaitGroup
	codes := make([]int, 2)
	locs := make([]string, 2)
	for i := range 2 {
		wg.Go(func() {
			<-start
			req := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(`{"sku":"B","quantity":1}`))
			req.Header.Set("Authorization", "Bearer demo")
			req.Header.Set("Idempotency-Key", "k8")
			rec := httptest.NewRecorder()
			api.handleOrder(rec, req)
			codes[i] = rec.Code
			locs[i] = rec.Header().Get("Location")
		})
	}
	close(start)
	wg.Wait()

	if codes[0] != 201 || codes[1] != 201 || locs[0] != locs[1] || api.stock["B"] != 2 {
		t.Fatalf("race failed: codes=%v locs=%v stockB=%d", codes, locs, api.stock["B"])
	}

	// Same key with changed quantity must return 409 Conflict without deducting stock.
	reqConflict := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(`{"sku":"B","quantity":2}`))
	reqConflict.Header.Set("Authorization", "Bearer demo")
	reqConflict.Header.Set("Idempotency-Key", "k8")
	recConflict := httptest.NewRecorder()
	api.handleOrder(recConflict, reqConflict)
	if recConflict.Code != http.StatusConflict || api.stock["B"] != 2 {
		t.Fatalf("expected 409 key_conflict with stockB=2, got code=%d stockB=%d", recConflict.Code, api.stock["B"])
	}
	t.Logf("verified: concurrent_201=%s stock_B=%d conflict_status=%d", locs[0], api.stock["B"], recConflict.Code)
}
