package portfolio

import (
	"math"
	"slices"
	"testing"
)

func TestRecency(t *testing.T) {
	c := NewCache(2)
	c.Put("A", 10)
	c.Put("B", 20)
	c.Get("A")
	c.Put("C", 30)
	if _, ok := c.Get("B"); ok {
		t.Fatal("B survived eviction")
	}
	c.Put("A", 0)
	if p, ok := c.Get("A"); !ok || p != 0 || c.recent.Len() != 2 || len(c.bySymbol) != 2 {
		t.Fatalf("A=%d present=%v size=%d", p, ok, c.recent.Len())
	}
	empty := NewCache(0)
	empty.Put("B", 1)
	if _, ok := empty.Get("B"); ok {
		t.Fatal("zero-capacity cache retained B")
	}
}

// Enumerate counts of each denomination independently of the dynamic program.
func enumerate(sizes []int, target int) int {
	if target == 0 {
		return 0
	}
	if len(sizes) == 0 {
		return -1
	}
	best := -1
	for n := 0; n*sizes[0] <= target; n++ {
		next := enumerate(sizes[1:], target-n*sizes[0])
		if next >= 0 && (best < 0 || n+next < best) {
			best = n + next
		}
	}
	return best
}
func TestLots(t *testing.T) {
	for _, sizes := range [][]int{{1, 3, 4}, {4, 6}, {}, {2, 2, 5}} {
		for target := 0; target <= 18; target++ {
			lots, ok := Lots(sizes, target)
			want := enumerate(sizes, target)
			if ok != (want >= 0) || ok && len(lots) != want {
				t.Fatalf("sizes=%v target=%d got=%v ok=%v want=%d", sizes, target, lots, ok, want)
			}
			sum := 0
			for _, size := range lots {
				if !slices.Contains(sizes, size) {
					t.Fatalf("unknown size %d", size)
				}
				sum += size
			}
			if ok && sum != target {
				t.Fatalf("sum %d want %d", sum, target)
			}
		}
	}
	for _, size := range []int{-1, 0} {
		if _, ok := Lots([]int{size}, 6); ok {
			t.Fatal("invalid size")
		}
	}
	if _, ok := Lots([]int{1}, math.MaxInt); ok {
		t.Fatal("overflow of table size")
	}
	if _, ok := Lots(nil, -1); ok {
		t.Fatal("negative target")
	}
}

func TestSchedule(t *testing.T) {
	input := []Meeting{{1, 3}, {2, 5}, {3, 4}, {4, 7}}
	got, ok := Schedule(input)
	if !ok || !slices.Equal(got, []Meeting{{1, 3}, {3, 4}, {4, 7}}) {
		t.Fatalf("got %v", got)
	}
	if _, ok := Schedule([]Meeting{{4, 4}}); ok {
		t.Fatal("empty interval")
	}
}

func BenchmarkLots(b *testing.B) {
	for i := 0; i < b.N; i++ {
		if _, ok := Lots([]int{1, 3, 4}, 10000); !ok {
			b.Fatal("unreachable")
		}
	}
}
