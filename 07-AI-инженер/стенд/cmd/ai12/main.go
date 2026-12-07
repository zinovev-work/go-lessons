package main

import (
	"errors"
	"fmt"
	"log"
	"os"
)

type verdict int

const (
	wrong verdict = iota
	partial
	correct
)

type sample struct {
	human verdict
	judge verdict
}

func matrix(data []sample) [3][3]int {
	var counts [3][3]int
	for _, s := range data {
		counts[s.human][s.judge]++
	}
	return counts
}

func fixture(n int) []sample {
	replies := make([]sample, 0, n)
	for i := 1; i <= n; i++ {
		gold := verdict((i - 1) % 3)
		j := gold
		switch {
		case gold == wrong && i%4 == 1:
			j = partial
		case gold == partial && i%5 == 0:
			j = correct
		case gold == correct && i%4 == 0:
			j = partial
		}
		replies = append(replies, sample{human: gold, judge: j})
	}
	return replies
}

func run(project string) error {
	var count int
	switch project {
	case "marketplace":
		count = 50
	case "investor":
		count = 40
	default:
		return errors.New("unknown project")
	}
	fmt.Printf("project=%s samples=%d judge=fixture-v1\n", project, count)
	rows := matrix(fixture(count))
	names := []string{"wrong", "partial", "correct"}
	var same, high, low int
	for i, row := range rows {
		fmt.Printf("human=%s -> %d,%d,%d\n", names[i], row[0], row[1], row[2])
		for j, cases := range row {
			switch {
			case i == j:
				same += cases
			case j > i:
				high += cases
			default:
				low += cases
			}
		}
	}
	fmt.Printf("agreement=%d/%d overrate=%d underrate=%d\n", same, count, high, low)
	fmt.Printf("false-pass=%d false-fail=%d\n", rows[wrong][correct]+rows[partial][correct], rows[correct][wrong]+rows[correct][partial])
	firstOrder := [2]string{"A", "B"}
	otherOrder := [2]string{"B", "A"}
	chooseFirst := func(pair [2]string) string { return pair[0] }
	fmt.Printf("pair A,B -> %s; pair B,A -> %s; stable=%t\n",
		chooseFirst(firstOrder),
		chooseFirst(otherOrder),
		chooseFirst(firstOrder) == chooseFirst(otherOrder),
	)
	return nil
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai12 marketplace|investor")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
