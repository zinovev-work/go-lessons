package s3archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
)

// ErrPayloadMismatch indicates an existing job ID was retried with different bytes.
var ErrPayloadMismatch = errors.New("другой оригинал для существующего задания")

// UploadRecord mirrors the metadata row stored in PostgreSQL/SQLite.
type UploadRecord struct {
	Job    string
	Size   int64
	SHA256 string
	Status string // "pending" or "ready"
}

// MetadataStore tracks pending -> ready state transitions per job.
type MetadataStore struct {
	mu      sync.Mutex
	records map[string]UploadRecord
}

// NewMetadataStore initializes an empty upload metadata store.
func NewMetadataStore() *MetadataStore {
	return &MetadataStore{records: make(map[string]UploadRecord)}
}

// UpsertPending records a pending upload or validates an existing job against the same size & digest.
func (m *MetadataStore) UpsertPending(job string, size int64, shaHex string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if prev, ok := m.records[job]; ok {
		if prev.Size != size || prev.SHA256 != shaHex {
			return fmt.Errorf("%s: %w", job, ErrPayloadMismatch)
		}
		return nil
	}
	m.records[job] = UploadRecord{Job: job, Size: size, SHA256: shaHex, Status: "pending"}
	return nil
}

// MarkReady flips a job from pending to ready once object integrity is verified.
func (m *MetadataStore) MarkReady(job string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.records[job]
	r.Status = "ready"
	m.records[job] = r
}

// Get returns the saved metadata record for a job.
func (m *MetadataStore) Get(job string) (UploadRecord, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.records[job]
	return r, ok
}

// Uploader streams payloads to an S3-compatible HTTP endpoint with HEAD deduplication and SHA-256 check.
// In production, plug in *http.Client{Timeout: 10*time.Second} or aws-sdk-go-v2 s3.Client.
type Uploader struct {
	client   *http.Client
	endpoint string
	meta     *MetadataStore
}

// NewUploader builds an S3 archival uploader.
func NewUploader(client *http.Client, endpoint string, meta *MetadataStore) *Uploader {
	return &Uploader{client: client, endpoint: endpoint, meta: meta}
}

// DigestStream calculates byte size and SHA-256 hex digest without loading the file if backed by io.ReadSeeker.
func DigestStream(r io.Reader) (size int64, shaHex string, err error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// Upload executes: digest -> DB pending -> HEAD -> conditional PUT -> GET digest verification -> DB ready.
func (u *Uploader) Upload(ctx context.Context, job string, data []byte, stopAfterPut bool) error {
	size, expectedSHA, err := DigestStream(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if err := u.meta.UpsertPending(job, size, expectedSHA); err != nil {
		return err
	}
	keyURL := fmt.Sprintf("%s/reports/%s", u.endpoint, job)

	headReq, err := http.NewRequestWithContext(ctx, http.MethodHead, keyURL, nil)
	if err != nil {
		return err
	}
	headResp, err := u.client.Do(headReq)
	if err != nil {
		return err
	}
	headResp.Body.Close()

	switch headResp.StatusCode {
	case http.StatusNotFound:
		putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, keyURL, bytes.NewReader(data))
		if err != nil {
			return err
		}
		putReq.ContentLength = size
		putReq.Header.Set("Content-Length", strconv.FormatInt(size, 10))
		putResp, err := u.client.Do(putReq)
		if err != nil {
			return err
		}
		putResp.Body.Close()
		if putResp.StatusCode != http.StatusOK && putResp.StatusCode != http.StatusCreated {
			return fmt.Errorf("PUT %d", putResp.StatusCode)
		}
	case http.StatusOK:
		// Object already uploaded on an earlier interrupted attempt; proceed to verification.
	default:
		return fmt.Errorf("HEAD %d", headResp.StatusCode)
	}

	if stopAfterPut {
		return errors.New("объект записан, квитанция pending")
	}

	getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, keyURL, nil)
	if err != nil {
		return err
	}
	getResp, err := u.client.Do(getReq)
	if err != nil {
		return err
	}
	defer getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %d", getResp.StatusCode)
	}
	gotSize, gotSHA, err := DigestStream(getResp.Body)
	if err != nil {
		return err
	}
	if gotSize != size || gotSHA != expectedSHA {
		return errors.New("содержимое объекта расходится с квитанцией")
	}
	u.meta.MarkReady(job)
	return nil
}
