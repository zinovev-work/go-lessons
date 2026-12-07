package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
)

type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type call struct {
	Name string
	Item string
	Key  string
}

type request struct {
	Tools   []tool
	Results []string
}

type script struct {
	Calls []call
}

func (s script) decide(q request) (call, bool) {
	i := len(q.Results)
	if i >= len(s.Calls) || len(q.Tools) != 2 {
		return call{}, false
	}
	return s.Calls[i], true
}

type desk struct {
	read, write string
	item        string
	approved    call
	journal     map[string]call
	hasTimedOut bool
	applied     int
}

func (d *desk) execute(ctx context.Context, c call) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c.Item != d.item {
		return "", errors.New("unknown item")
	}
	switch c.Name {
	case d.read:
		if !d.hasTimedOut {
			d.hasTimedOut = true
			return "", context.DeadlineExceeded
		}
		return "found " + c.Item, nil
	case d.write:
		if c != d.approved || c.Key == "" {
			return "needs approval", nil
		}
		if previous, ok := d.journal[c.Key]; ok {
			if previous != c {
				return "", errors.New("key reused for another action")
			}
			return "replayed", nil
		}
		d.journal[c.Key] = c
		d.applied++
		return "applied", nil
	default:
		return "", errors.New("unknown tool")
	}
}

func loop(ctx context.Context, agent script, d *desk, tools []tool) error {
	req := request{Tools: tools, Results: make([]string, 0, 5)}
	for step := 1; ; step++ {
		c, ok := agent.decide(req)
		if !ok {
			return nil
		}
		if step > 5 {
			fmt.Printf("step=%d blocked by limit\n", step)
			return nil
		}
		result, err := d.execute(ctx, c)
		if c.Name == d.read && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			fmt.Printf("step=%d read timeout: retry\n", step)
			result, err = d.execute(ctx, c)
		}
		if err != nil {
			return fmt.Errorf("tool %s: %w", c.Name, err)
		}
		fmt.Printf("step=%d tool=%s result=%s\n", step, c.Name, result)
		req.Results = append(req.Results, result)
	}
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: ai06 marketplace|investor")
	}
	d := desk{journal: make(map[string]call)}
	switch os.Args[1] {
	case "marketplace":
		d.read, d.write, d.item = "read_order", "reserve_stock", "O-7"
	case "investor":
		d.read, d.write, d.item = "read_quote", "cancel_import", "I-7"
	default:
		log.Fatal("unknown project")
	}
	registry := []tool{
		{Name: d.read, Description: "Read a record", Parameters: json.RawMessage(
			`{"type":"object","properties":{"item":{"type":"string"}},"required":["item"],"additionalProperties":false}`,
		)},
		{Name: d.write, Description: "Propose a change", Parameters: json.RawMessage(
			`{"type":"object","properties":{"item":{"type":"string"},"key":{"type":"string"}},"required":["item","key"],"additionalProperties":false}`,
		)},
	}
	reader := call{Name: d.read, Item: d.item}
	proposal := call{Name: d.write, Item: d.item, Key: "action-7"}
	fmt.Printf("tools=%s\n", strings.Join([]string{d.read, d.write}, ","))
	if err := loop(context.Background(), script{Calls: []call{reader, proposal}}, &d, registry); err != nil {
		log.Fatal(err)
	}
	d.approved = proposal
	fmt.Println("operator approved action-7")
	if err := loop(context.Background(), script{Calls: []call{proposal, proposal, reader, reader, reader, proposal}}, &d, registry); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("mutations=%d\n", d.applied)
	if d.applied != 1 {
		log.Fatal("unexpected number of mutations")
	}
}
