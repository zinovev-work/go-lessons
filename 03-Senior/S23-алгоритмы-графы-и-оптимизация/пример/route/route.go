package route

import (
	"container/heap"
	"maps"
	"math"
	"slices"
)

type Edge struct {
	To      string
	Minutes int
}

type arrival struct {
	node string
	cost int
}

type frontier []arrival

func (f frontier) Len() int           { return len(f) }
func (f frontier) Less(i, j int) bool { return f[i].cost < f[j].cost }
func (f frontier) Swap(i, j int)      { f[i], f[j] = f[j], f[i] }
func (f *frontier) Push(x any)        { *f = append(*f, x.(arrival)) }
func (f *frontier) Pop() any {
	last := len(*f) - 1
	x := (*f)[last]
	(*f)[last] = arrival{}
	*f = (*f)[:last]
	return x
}

func Shortest(graph map[string][]Edge, start, goal string) ([]string, int, bool) {
	for _, edges := range graph {
		for _, edge := range edges {
			if edge.Minutes < 0 {
				return nil, 0, false
			}
		}
	}
	dist := map[string]int{start: 0}
	parent := make(map[string]string)
	work := frontier{{node: start}}
	for work.Len() > 0 {
		current := heap.Pop(&work).(arrival)
		if current.cost != dist[current.node] {
			continue
		}
		if current.node == goal {
			path := []string{goal}
			for node := goal; node != start; {
				node = parent[node]
				path = append(path, node)
			}
			slices.Reverse(path)
			return path, current.cost, true
		}
		for _, edge := range graph[current.node] {
			if current.cost > math.MaxInt-edge.Minutes {
				continue
			}
			cost := current.cost + edge.Minutes
			old, found := dist[edge.To]
			if found && old <= cost {
				continue
			}
			dist[edge.To] = cost
			parent[edge.To] = current.node
			heap.Push(&work, arrival{edge.To, cost})
		}
	}
	return nil, 0, false
}

func Order(nodes []string, next map[string][]string) ([]string, bool) {
	degree := make(map[string]int, len(nodes))
	for _, node := range nodes {
		if _, found := degree[node]; found {
			return nil, false
		}
		degree[node] = 0
	}
	for from := range next {
		if _, found := degree[from]; !found {
			return nil, false
		}
		for _, to := range next[from] {
			if _, found := degree[to]; !found {
				return nil, false
			}
			degree[to]++
		}
	}
	var queue []string
	for _, node := range nodes {
		if degree[node] == 0 {
			queue = append(queue, node)
		}
	}
	for i := 0; i < len(queue); i++ {
		for _, to := range next[queue[i]] {
			degree[to]--
			if degree[to] == 0 {
				queue = append(queue, to)
			}
		}
	}
	return queue, len(queue) == len(nodes)
}

func ValidOrder(nodes []string, next map[string][]string, result []string) bool {
	if len(result) != len(nodes) {
		return false
	}
	position := make(map[string]int, len(nodes))
	for _, node := range nodes {
		if _, duplicate := position[node]; duplicate {
			return false
		}
		position[node] = -1
	}
	for i, node := range result {
		old, declared := position[node]
		if !declared || old >= 0 {
			return false
		}
		position[node] = i
	}
	for node, children := range next {
		from, declared := position[node]
		if !declared {
			return false
		}
		for _, child := range children {
			to, declared := position[child]
			if !declared || from >= to {
				return false
			}
		}
	}
	return true
}

// LimitedCost finds a least-cost path with at most maxEdges transitions.
func LimitedCost(graph map[string][]Edge, start, goal string, maxEdges int) (int, bool) {
	if maxEdges < 0 {
		return 0, false
	}
	for _, edges := range graph {
		for _, edge := range edges {
			if edge.Minutes < 0 {
				return 0, false
			}
		}
	}
	dist := map[string]int{start: 0}
	for step := 0; step < maxEdges; step++ {
		next := maps.Clone(dist)
		improved := false
		for from, edges := range graph {
			prefix, exists := dist[from]
			if !exists {
				continue
			}
			for _, edge := range edges {
				if prefix > math.MaxInt-edge.Minutes {
					continue
				}
				candidate := prefix + edge.Minutes
				old, known := next[edge.To]
				if !known || candidate < old {
					next[edge.To] = candidate
					improved = true
				}
			}
		}
		if !improved {
			break
		}
		dist = next
	}
	cost, ok := dist[goal]
	return cost, ok
}
