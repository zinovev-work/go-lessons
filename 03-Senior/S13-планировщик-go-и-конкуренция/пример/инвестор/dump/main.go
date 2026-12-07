package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"time"

	"example.com/investor/labs/s13"
)

func main() {
	mode := flag.String("mode", "wide", "wide или short")
	workers := flag.Int("workers", 4, "число работников")
	flag.Parse()
	catalog, r := s13.NewQuotes(s13.Prices), s13.NewReports()
	stop := make(chan struct{})
	for i := 0; i < *workers; i++ {
		go func(id int) {
			o := s13.NewAccount(id, 500)
			for {
				select {
				case <-stop:
					return
				default:
					if *mode == "wide" {
						s13.ValueWide(catalog, r, o)
					} else {
						s13.ValueShort(catalog, r, o)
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
