package ownership

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestOwnership(t *testing.T) {
	for _, capacity := range []int{0, 1} {
		for _, clone := range []bool{false, true} {
			t.Run(fmt.Sprintf("cap-%d/copy-%t", capacity, clone), func(t *testing.T) {
				var got []string
				want := []string{"ABC", "DEF", "GHI"}
				Run(context.Background(), want, capacity, clone, func(_ context.Context, row []byte) { got = append(got, string(row)) })
				t.Log(got)
				if !slices.Equal(got, want) {
					t.Fatal(got)
				}
			})
		}
	}
}
func TestOwnerExit(t *testing.T) {
	for _, clone := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		started := make(chan struct{})
		finished := make(chan struct{})
		exited := make(chan struct{})
		go func() {
			Run(ctx, []string{"ABC"}, 1, clone, func(ctx context.Context, _ []byte) {
				close(started)
				<-ctx.Done()
				close(finished)
			})
			close(exited)
		}()
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-started:
		case <-timer.C:
			cancel()
			t.Fatal("обработка не началась")
		}
		cancel()
		select {
		case <-exited:
		case <-timer.C:
			t.Fatal("горутина продолжает держать буфер")
		}
		timer.Stop()
		select {
		case <-finished:
			t.Log("обработчик вышел", clone)
		default:
			t.Fatal("Run вернулся до обработчика")
		}
	}
}
