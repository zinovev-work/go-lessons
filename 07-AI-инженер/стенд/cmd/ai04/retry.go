package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"example.com/go-lessons/ai/model"
)

func retry(ctx context.Context, g model.Generator, input model.Input) (model.Reply, error) {
	for attempt := 1; ; attempt++ {
		reply, err := g.Generate(ctx, input)
		var limit *model.HTTPError
		if !errors.As(err, &limit) || limit.Status != http.StatusTooManyRequests || attempt == 3 {
			return reply, err
		}
		delay := retryDelay(limit.RetryAfter, attempt, time.Now())
		delay += time.Duration(rand.IntN(20)) * time.Millisecond
		deadline, ok := ctx.Deadline()
		if ok && delay >= time.Until(deadline) {
			return model.Reply{}, fmt.Errorf("retry exceeds request budget: %w", err)
		}
		fmt.Printf("attempt=%d status=429 retry-after=%q\n", attempt, limit.RetryAfter)
		if err := pause(ctx, delay); err != nil {
			return model.Reply{}, err
		}
	}
}

func retryDelay(header string, attempt int, now time.Time) time.Duration {
	const maxDelay = time.Duration(1<<63 - 1)
	if seconds, err := strconv.ParseInt(header, 10, 64); err == nil && seconds >= 0 {
		if seconds > int64(maxDelay/time.Second)-1 {
			return maxDelay - time.Second
		}
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(header); err == nil {
		return min(max(when.Sub(now), 0), maxDelay-time.Second)
	}
	return 50 * time.Millisecond << (attempt - 1)
}

func pause(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
