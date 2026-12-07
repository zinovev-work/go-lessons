package portfolio

import (
	"cmp"
	"container/list"
	"math"
	"slices"
)

type quote struct {
	symbol string
	price  int64
}

type Cache struct {
	capacity int
	recent   *list.List
	bySymbol map[string]*list.Element
}

func NewCache(capacity int) *Cache {
	if capacity < 0 {
		panic("negative cache capacity")
	}
	return &Cache{
		capacity: capacity,
		recent:   list.New(),
		bySymbol: make(map[string]*list.Element),
	}
}

func (c *Cache) Get(symbol string) (int64, bool) {
	element, ok := c.bySymbol[symbol]
	if !ok {
		return 0, false
	}
	c.recent.MoveToFront(element)
	return element.Value.(quote).price, true
}

func (c *Cache) Put(symbol string, price int64) {
	if c.capacity == 0 {
		return
	}
	value := quote{symbol: symbol, price: price}
	if element, ok := c.bySymbol[symbol]; ok {
		element.Value = value
		c.recent.MoveToFront(element)
		return
	}
	c.bySymbol[symbol] = c.recent.PushFront(value)
	if c.recent.Len() > c.capacity {
		evicted := c.recent.Remove(c.recent.Back()).(quote)
		delete(c.bySymbol, evicted.symbol)
	}
}

// Lots returns one minimum-size multiset; an empty solution has size zero.
// The caller budgets O(target) memory for the table.
func Lots(sizes []int, target int) ([]int, bool) {
	if target < 0 || target == math.MaxInt {
		return nil, false
	}
	for _, size := range sizes {
		if size <= 0 {
			return nil, false
		}
	}
	type choice struct{ count, last int }
	table := make([]choice, target+1)
	for amount := 1; amount <= target; amount++ {
		for _, size := range sizes {
			previous := amount - size
			if previous < 0 || (previous > 0 && table[previous].last == 0) {
				continue
			}
			count := table[previous].count + 1
			if table[amount].last == 0 || table[amount].count > count {
				table[amount] = choice{count, size}
			}
		}
	}
	var lots []int
	for target > 0 {
		size := table[target].last
		if size == 0 {
			return nil, false
		}
		lots = append(lots, size)
		target -= size
	}
	return lots, true
}

type Meeting struct{ Start, End int }

// Schedule selects a maximum-cardinality set of nonempty, half-open intervals.
func Schedule(input []Meeting) ([]Meeting, bool) {
	sorted := slices.Clone(input)
	for _, m := range sorted {
		if m.Start >= m.End {
			return nil, false
		}
	}
	slices.SortFunc(sorted, func(a, b Meeting) int { return cmp.Compare(a.End, b.End) })
	var kept []Meeting
	for _, m := range sorted {
		if len(kept) == 0 || m.Start >= kept[len(kept)-1].End {
			kept = append(kept, m)
		}
	}
	return kept, true
}
