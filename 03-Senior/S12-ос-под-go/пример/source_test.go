package poll

import (
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// Читатель и источник — реальные TCP-сокеты, поэтому ожидание видно в net-профиле.
func TestSourceWait(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	src, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err := c.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { time.Sleep(100 * time.Millisecond); _, err := src.Write([]byte{5}); done <- err }()
	var price [1]byte
	_, readErr := io.ReadFull(c, price[:])
	writeErr := <-done
	if readErr != nil || writeErr != nil || price[0] != 5 {
		t.Fatalf("price=%d write=%v read=%v", price[0], writeErr, readErr)
	}
	if err := c.SetReadDeadline(time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	n, err := c.Read(price[:])
	if n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("deadline: n=%d err=%v", n, err)
	}
	if err := c.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	n, err = c.Read(price[:])
	if n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("close: n=%d err=%v", n, err)
	}
}

func TestComputeWindow(t *testing.T) {
	prices := make([]int64, 3*65536)
	for i := 0; i < len(prices); i += 3 {
		prices[i], prices[i+1], prices[i+2] = 100, 102, 99
	}
	end := time.Now().Add(100 * time.Millisecond)
	count := 0
	for time.Now().Before(end) {
		if got := deviation(prices, 100); got != 5*65536 {
			t.Fatalf("value=%d", got)
		}
		count++
	}
	if count == 0 {
		t.Fatal("нет завершённых оценок")
	}
	t.Logf("оценок=%d", count)
}
