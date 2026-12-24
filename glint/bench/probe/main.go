// Command probe measures one scanner in a fresh process.
package main

import (
	"os"
	"runtime"
	"strings"
)

func heap() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func main() {
	println("Initial heap in bytes", heap())
	if len(os.Args) != 2 {
		return
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	lines := strings.Split(string(data), "\n")
	before := heap()
	scan(os.Args[1], lines)
	println("Retained bytes", heap()-before)
	runtime.KeepAlive(lines)
}
