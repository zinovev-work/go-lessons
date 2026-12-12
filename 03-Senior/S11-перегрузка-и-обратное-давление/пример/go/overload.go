package overloadlab

import (
	"sync"
	"sync/atomic"
)

type Policy int

const (
	PolicyNested  Policy = iota // (3, 3, 3) -> 27 attempts per request
	PolicySingle                // (1, 1, 3) -> 3 attempts per request
	PolicyLimited               // admission semaphore cap 4 + single retry layer (1, 1, 3)
)

type Downstream struct {
	mu      sync.Mutex
	sem     chan struct{}
	gate    chan struct{}
	down    atomic.Bool
	Calls   atomic.Int64
	Applied map[string]int64
}

func NewDownstream(maxConcurrent int) *Downstream {
	ch := make(chan struct{})
	close(ch)
	return &Downstream{
		sem:     make(chan struct{}, maxConcurrent),
		gate:    ch,
		Applied: make(map[string]int64),
	}
}

func (d *Downstream) Post(key string, delta int64) int {
	d.Calls.Add(1)
	if key == "invalid" {
		return 400
	}
	select {
	case d.sem <- struct{}{}:
		defer func() { <-d.sem }()
	default:
		return 503
	}
	<-d.gate
	if d.down.Load() {
		return 503
	}
	d.mu.Lock()
	if _, ok := d.Applied[key]; !ok {
		d.Applied[key] = delta
	}
	d.mu.Unlock()
	return 200
}

// Call executes layered retries according to budgets (stop retrying on 4xx!).
func Call(d *Downstream, key string, delta int64, budgets []int) int {
	if len(budgets) == 0 {
		return d.Post(key, delta)
	}
	status := 503
	for range budgets[0] {
		status = Call(d, key, delta, budgets[1:])
		if status < 500 {
			break
		}
	}
	return status
}

// RunWave sends n concurrent client intentions under the selected retry/admission policy.
func RunWave(policy Policy, n int) (downstreamCalls int64, rejected429 int, ok200 int, sumDelta int64) {
	ds := NewDownstream(4)
	ds.down.Store(true)
	gate := make(chan struct{})
	ds.gate = gate
	admission := make(chan struct{}, 4)

	budgets := []int{1, 1, 3}
	if policy == PolicyNested {
		budgets = []int{3, 3, 3}
	}

	var admittedOrRejected sync.WaitGroup
	admittedOrRejected.Add(n)
	go func() {
		admittedOrRejected.Wait()
		close(gate)
	}()

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failedKeys []string

	for i := range n {
		key := string(rune('A' + i))
		wg.Go(func() {
			<-start
			if policy == PolicyLimited {
				select {
				case admission <- struct{}{}:
					admittedOrRejected.Done()
					defer func() { <-admission }()
				default:
					admittedOrRejected.Done()
					mu.Lock()
					rejected429++
					failedKeys = append(failedKeys, key)
					mu.Unlock()
					return
				}
			} else {
				admittedOrRejected.Done()
			}
			st := Call(ds, key, -2, budgets)
			mu.Lock()
			if st != 200 {
				failedKeys = append(failedKeys, key)
			}
			mu.Unlock()
		})
	}
	close(start)
	wg.Wait()

	// Downstream recovers; caller replays failed intentions once with original idempotency keys.
	ds.down.Store(false)
	for _, k := range failedKeys {
		if ds.Post(k, -2) == 200 {
			ok200++
		}
	}
	// Verify permanent 400 error is never retried.
	_ = Call(ds, "invalid", -2, []int{3, 3, 3})

	ds.mu.Lock()
	for _, v := range ds.Applied {
		sumDelta += v
	}
	ds.mu.Unlock()

	return ds.Calls.Load(), rejected429, len(ds.Applied), sumDelta
}
