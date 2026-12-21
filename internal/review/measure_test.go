//go:build unix

package review

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

// TestMeasureBuild times Build on the repository named by REVIEW_MEASURE_DIR:
// the first read, warm reads, and a read after one file (REVIEW_MEASURE_TOUCH)
// changes. It is skipped without the variable.
func TestMeasureBuild(t *testing.T) {
	dir := os.Getenv("REVIEW_MEASURE_DIR")
	if dir == "" {
		t.Skip("REVIEW_MEASURE_DIR is not set")
	}
	ctx := context.Background()
	base, err := ResolveBase(ctx, dir, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Dir: dir, Base: base, Context: 3, MaxUntracked: 1 << 20}
	if os.Getenv("REVIEW_MEASURE_ENGINE") != "" {
		opt.Engine = NewEngine()
	}
	run := func() (time.Duration, uint64, *Diff) {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		a := ms.TotalAlloc
		st := time.Now()
		d, err := Build(ctx, opt)
		took := time.Since(st)
		if err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&ms)
		return took, ms.TotalAlloc - a, d
	}
	open, openAlloc, d := run()
	var warm []time.Duration
	for range 5 {
		w, _, _ := run()
		warm = append(warm, w)
	}
	slices.Sort(warm)
	touch := filepath.Join(dir, os.Getenv("REVIEW_MEASURE_TOUCH"))
	orig, err := os.ReadFile(touch)
	if err != nil {
		t.Fatal(err)
	}
	var refresh []time.Duration
	for i := range 5 {
		if err := os.WriteFile(touch, append(append([]byte{}, orig...), fmt.Sprintf("// touch %d\n", i)...), 0o644); err != nil {
			t.Fatal(err)
		}
		r, _, _ := run()
		refresh = append(refresh, r)
	}
	_ = os.WriteFile(touch, orig, 0o644)
	slices.Sort(refresh)
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	var children syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_CHILDREN, &children)
	lines := 0
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			lines += len(h.Lines)
		}
	}
	t.Logf("MEASURE dir=%s files=%d lines=%d open=%v warm_median=%v refresh_median=%v open_alloc=%dKiB rss_self=%dMiB rss_child_max=%dMiB",
		filepath.Base(dir), len(d.Files), lines, open.Round(time.Millisecond), warm[2].Round(time.Millisecond), refresh[2].Round(time.Millisecond),
		openAlloc>>10, ru.Maxrss>>10, children.Maxrss>>10)
}
