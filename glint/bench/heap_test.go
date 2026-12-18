//go:build crayon

package bench

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"testing"

	"samouly.fun/twig/crayon"
	"tuios.dev/glint"
)

func heapNow() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// TestFirstUseHeap prints the heap that first use of each language in the
// corpus keeps, for WHICH=glint or WHICH=crayon. Run it alone, once per
// engine, so the other engine's tables are not counted.
func TestFirstUseHeap(t *testing.T) {
	which := os.Getenv("WHICH")
	if which == "" {
		t.Skip("set WHICH=glint or WHICH=crayon")
	}
	type in struct {
		path  string
		lines []string
	}
	var ins []in
	dirs, _ := os.ReadDir(corpus)
	for _, d := range dirs {
		ents, _ := os.ReadDir(filepath.Join(corpus, d.Name()))
		for _, e := range ents {
			n := e.Name()
			if strings.HasSuffix(n, ".ref") || n == "SOURCES" {
				continue
			}
			data, _ := os.ReadFile(filepath.Join(corpus, d.Name(), n))
			ins = append(ins, in{filepath.Join(corpus, d.Name(), n), strings.Split(string(data), "\n")})
			break
		}
	}
	var keep []any
	if os.Getenv("HEAPPROF") != "" {
		runtime.MemProfileRate = 1
	}
	before := heapNow()
	for _, f := range ins {
		switch which {
		case "glint":
			var st glint.State
			gl := glint.Detect(f.path, f.lines[0])
			for _, ln := range f.lines {
				st, _ = gl.Line(st, ln, nil)
			}
			keep = append(keep, gl)
		case "crayon":
			l := crayon.Detect(f.path, f.lines[0])
			if l == nil {
				continue
			}
			s := crayon.NewScanner(l)
			for _, ln := range f.lines {
				_ = s.ScanLine(nil, ln)
			}
			keep = append(keep, s)
		}
	}
	after := heapNow()
	if p := os.Getenv("HEAPPROF"); p != "" {
		f, _ := os.Create(p)
		pprof.WriteHeapProfile(f)
		f.Close()
	}
	t.Logf("FIRSTUSE %s %d langs retained heap %.1f KiB", which, len(ins), float64(int64(after)-int64(before))/1024)
	runtime.KeepAlive(keep)
	runtime.KeepAlive(ins)
}
