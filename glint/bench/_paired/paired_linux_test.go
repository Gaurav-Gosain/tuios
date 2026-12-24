//go:build crayon

package bench

import (
	"slices"
	"syscall"
	"testing"

	old "local/old"

	"samouly.fun/crayon"
	"tuios.dev/glint"
)

func userTime(t *testing.T) int64 {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		t.Fatal(err)
	}
	return r.Utime.Nano()
}

func TestPaired(t *testing.T) {
	groups := map[string][]file{}
	var names []string
	for _, f := range loadFiles(t) {
		if groups[f.lang] == nil {
			names = append(names, f.lang)
		}
		groups[f.lang] = append(groups[f.lang], f)
	}
	if len(names) == 0 {
		t.Fatal("Run fetch.sh to get the corpus.")
	}
	slices.Sort(names)
	for _, name := range names {
		compareScanners(t, name, groups[name])
	}
}

func compareScanners(t *testing.T, name string, fs []file) {
	var size, lines int
	var current []glint.Lang
	var previous []old.Lang
	var other []*crayon.Language
	for _, f := range fs {
		current = append(current, glint.Detect(f.path, f.lines[0]))
		previous = append(previous, old.Detect(f.path, f.lines[0]))
		other = append(other, crayon.Detect(f.path, f.lines[0]))
		for _, s := range f.lines {
			size += len(s) + 1
			lines++
		}
	}
	var a []old.Token
	var b []glint.Token
	var d []crayon.Span
	scans := []func(){
		func() {
			for i, f := range fs {
				var st old.State
				for _, s := range f.lines {
					st, a = previous[i].Line(st, s, a[:0])
				}
			}
		},
		func() {
			for i, f := range fs {
				var st glint.State
				for _, s := range f.lines {
					st, b = current[i].Line(st, s, b[:0])
				}
			}
		},
		func() {
			for i, f := range fs {
				sc := crayon.NewScanner(other[i])
				for _, s := range f.lines {
					d = sc.ScanLine(d[:0], s)
				}
			}
		},
	}
	const runs, rounds = 11, 60
	n := 1 + 250000/size
	var rates [3][]float64
	var allocations [3]float64
	for i, f := range scans {
		allocations[i] = testing.AllocsPerRun(5, f)
	}
	for run := range runs {
		var elapsed [3]int64
		for round := range rounds {
			for j := range scans {
				idx := (j + round + run) % len(scans)
				start := userTime(t)
				for range n {
					scans[idx]()
				}
				elapsed[idx] += userTime(t) - start
			}
		}
		for j := range scans {
			rates[j] = append(rates[j], 1000*float64(n*size*rounds)/float64(elapsed[j]))
		}
	}
	for i, label := range []string{"old", "new", "crayon"} {
		slices.Sort(rates[i])
		t.Logf("%s %s %.1f median %.1f best MB/s %.0f allocations in %d lines", name, label, rates[i][runs/2], rates[i][runs-1], allocations[i], lines)
	}
}
