package s3archive

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"testing"
)

type memS3Transport struct {
	mu       sync.Mutex
	objects  map[string][]byte
	putCount int
}

func (m *memS3Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.objects == nil {
		m.objects = make(map[string][]byte)
	}
	key := req.URL.Path
	switch req.Method {
	case http.MethodHead:
		body, ok := m.objects[key]
		if !ok {
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Request: req}, nil
		}
		return &http.Response{
			StatusCode:    http.StatusOK,
			ContentLength: int64(len(body)),
			Body:          http.NoBody,
			Request:       req,
		}, nil
	case http.MethodPut:
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		m.objects[key] = raw
		m.putCount++
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: req}, nil
	case http.MethodGet:
		body, ok := m.objects[key]
		if !ok {
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Request: req}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader(body)),
			Request:    req,
		}, nil
	default:
		return &http.Response{StatusCode: http.StatusMethodNotAllowed, Body: http.NoBody, Request: req}, nil
	}
}

func TestS3CrashRecoveryAndTamperDetection(t *testing.T) {
	s3 := &memS3Transport{}
	client := &http.Client{Transport: s3}
	meta := NewMetadataStore()
	up := NewUploader(client, "http://s3.local", meta)
	ctx := context.Background()
	report := []byte("sku,price_kopecks\nA,199\n")

	// 1. Crash after PUT before marking metadata ready.
	if err := up.Upload(ctx, "upload-7", report, true); err == nil {
		t.Fatal("expected simulated crash error")
	}
	rec, ok := meta.Get("upload-7")
	if !ok || rec.Status != "pending" || s3.putCount != 1 {
		t.Fatalf("unexpected pending state: rec=%+v ok=%v puts=%d", rec, ok, s3.putCount)
	}

	// 2. Retry finds object via HEAD (no duplicate PUT), verifies SHA-256, marks ready.
	if err := up.Upload(ctx, "upload-7", report, false); err != nil {
		t.Fatalf("unexpected retry error: %v", err)
	}
	rec, _ = meta.Get("upload-7")
	if rec.Status != "ready" || s3.putCount != 1 {
		t.Fatalf("unexpected ready state: rec=%+v puts=%d", rec, s3.putCount)
	}

	// 3. Different payload under the same job ID fails explicitly.
	if err := up.Upload(ctx, "upload-7", []byte("sku,price_kopecks\nA,299\n"), false); !errors.Is(err, ErrPayloadMismatch) {
		t.Fatalf("expected ErrPayloadMismatch, got %v", err)
	}

	// 4. Corrupting the stored S3 object is detected on GET digest verification.
	s3.mu.Lock()
	s3.objects["/reports/upload-8"] = []byte("corrupted")
	s3.mu.Unlock()
	if err := up.Upload(ctx, "upload-8", report, false); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	t.Logf("verified: puts=%d status=%s size=%d", s3.putCount, rec.Status, rec.Size)
}
