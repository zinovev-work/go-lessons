package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
)

type example struct {
	id      int
	group   int
	hasGold bool
}

type result struct {
	count, fields, rows, answer      int
	found, relevant, refused, noGold int
}

type variant struct {
	name         string
	degradeEvery int
}

func split(total int) (tune, heldout []example) {
	tune, heldout = make([]example, 0), make([]example, 0)
	for i := 1; i <= total; i++ {
		group := (i-1)/2 + 1
		entry := example{id: i, group: group, hasGold: i%5 != 0}
		if group <= 20 && total == 60 || group <= 14 && total == 40 {
			tune = append(tune, entry)
			continue
		}
		heldout = append(heldout, entry)
	}
	return tune, heldout
}

func score(data []example, v variant) result {
	r := result{count: len(data)}
	for _, c := range data {
		isFailure := c.id%v.degradeEvery == 0
		r.fields += 4
		if isFailure {
			r.fields--
		} else {
			r.rows++
		}
		if c.hasGold {
			r.relevant++
			if c.id%11 != 0 {
				r.found++
				if !isFailure {
					r.answer++
				}
			}
		} else {
			r.noGold++
			if !isFailure {
				r.refused++
			}
		}
	}
	return r
}

func show(stage string, v variant, r result, rag bool) {
	fmt.Printf("%s %s records=%d/%d fields=%d/%d\n", stage, v.name, r.rows, r.count, r.fields, 4*r.count)
	if rag {
		fmt.Printf("%s %s retrieval=%d/%d supported=%d/%d refusals=%d/%d\n",
			stage, v.name, r.found, r.relevant, r.answer, r.relevant, r.refused, r.noGold,
		)
	}
}

func run(project, candidate string, enforce bool) error {
	total := 60
	if project == "investor" {
		total = 40
	} else if project != "marketplace" {
		return errors.New("unknown project")
	}
	tune, holdout := split(total)
	rag := project == "marketplace"
	fmt.Printf("project=%s train=%d heldout=%d fixture=eval-v1\n", project, len(tune), len(holdout))
	var variants = []variant{
		{name: "baseline", degradeEvery: 7},
		{name: "prompt-v2", degradeEvery: 19},
		{name: "cheap", degradeEvery: 4},
	}
	var selected variant
	for _, v := range variants {
		show("tune", v, score(tune, v), rag)
		if v.name == candidate {
			selected = v
		}
	}
	if selected.name == "" {
		return errors.New("unknown release candidate")
	}
	final := score(holdout, selected)
	show("heldout", selected, final, rag)
	passRecords := final.rows*100 >= final.count*90
	passAnswers := !rag || (final.answer+final.refused)*100 >= final.count*85
	fmt.Printf("gate records>=90 pass=%t\n", passRecords)
	if rag {
		fmt.Printf("gate assistant>=85 pass=%t\n", passAnswers)
	}
	if enforce && (!passRecords || !passAnswers) {
		return errors.New("release threshold failed")
	}
	return nil
}

func main() {
	log.SetFlags(0)
	candidate := flag.String("candidate", "prompt-v2", "release candidate selected using the tune split")
	enforce := flag.Bool("ci", false, "fail below release thresholds")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: ai11 [-candidate name] [-ci] marketplace|investor")
	}
	if err := run(flag.Arg(0), *candidate, *enforce); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
