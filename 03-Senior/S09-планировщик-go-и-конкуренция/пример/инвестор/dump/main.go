package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"time"

	"example.com/investor/labs/s09"
)

func main() {
	mode := flag.String("mode", "wide", "wide или short")
	workers := flag.Int("workers", 4, "число работников")
	flag.Parse()
	catalog, r := s09.NewQuotes(s09.Prices), s09.NewReports()
	stop := make(chan struct{})
	for i := 0; i < *workers; i++ {
		go func(id int) {
			o := s09.NewAccount(id, 500)
			for {
				select {
				case <-stop:
					return
				default:
					if *mode == "wide" {
						s09.ValueWide(catalog, r, o)
					} else {
						s09.ValueShort(catalog, r, o)
					}
				}
			}
		}(i)
	}
	time.Sleep(300 * time.Millisecond)
	fmt.Fprintln(os.Stderr, "горутин:", runtime.NumGoroutine())
	pprof.Lookup("goroutine").WriteTo(os.Stdout, 1)
	close(stop)
}
