package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"strconv"
)

func collect(count, size, width int, clone bool) [][]byte {
	var out [][]byte
	for i := 0; i < count; i++ {
		buf := make([]byte, size)
		for j := 0; j < width; j++ {
			buf[j] = byte(i + j)
		}
		header := buf[:width:width]
		if clone {
			header = append([]byte(nil), header...)
		}
		out = append(out, header)
	}
	return out
}

func run() error {
	if len(os.Args) != 4 {
		return fmt.Errorf("нужны режим share/copy, набор shop/invest и путь профиля")
	}
	mode, set, path := os.Args[1], os.Args[2], os.Args[3]
	if mode != "share" && mode != "copy" {
		return fmt.Errorf("неизвестный режим %q", mode)
	}
	count, size, width := 64, 1<<20, 16
	switch set {
	case "invest":
		count, size, width = 128, 256<<10, 32
	case "shop":
	default:
		return fmt.Errorf("неизвестный набор %q", set)
	}
	rows := collect(count, size, width, mode == "copy")
	sum := 0
	for i, row := range rows {
		if len(row) != width {
			return fmt.Errorf("длина строки %d", i)
		}
		for j, v := range row {
			if v != byte(i+j) {
				return fmt.Errorf("расхождение в строке %d, байт %d", i, j)
			}
		}
		sum += int(row[0])
	}
	if len(rows) != count || sum != count*(count-1)/2 {
		return fmt.Errorf("неполный набор: %d %d", len(rows), sum)
	}
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	fmt.Println(mode, "строк", len(rows), "полезных байтов", width*len(rows), "сумма", sum)
	fmt.Println("heap", mem.HeapAlloc, "выделено", mem.TotalAlloc, "циклы", strconv.Itoa(int(mem.NumGC)))
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = pprof.WriteHeapProfile(f)
	closeErr := f.Close()
	runtime.KeepAlive(rows)
	if err != nil {
		return err
	}
	return closeErr
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
