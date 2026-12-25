package tuie2e

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

const wallTick = 20 * time.Millisecond

// wallClock says where the wall time of a run goes. It samples the stack of
// the goroutine that runs the current test, and charges the time since the
// last sample to that stack. With TUIOS_E2E_WALL set, the run ends with one
// WALL line for each stack: milliseconds, test, state, and the calls from the
// outermost to the innermost.
type wallClock struct {
	spent map[wallKey]time.Duration
	test  string
	stop  chan struct{}
	done  chan struct{}
}

type wallKey struct{ test, state, calls string }

func startWallClock() *wallClock {
	if os.Getenv("TUIOS_E2E_WALL") == "" {
		return nil
	}
	w := &wallClock{spent: map[wallKey]time.Duration{}, stop: make(chan struct{}), done: make(chan struct{})}
	go w.run()
	return w
}

func (w *wallClock) run() {
	defer close(w.done)
	buf := make([]byte, 1<<20)
	last := time.Now()
	tick := time.NewTicker(wallTick)
	defer tick.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-tick.C:
		}
		n := runtime.Stack(buf, true)
		now := time.Now()
		if state, calls, test := testStack(string(buf[:n])); calls != "" {
			if test != "" {
				w.test = test
			}
			w.spent[wallKey{w.test, state, calls}] += now.Sub(last)
		}
		last = now
	}
}

func (w *wallClock) report(out io.Writer) {
	if w == nil {
		return
	}
	close(w.stop)
	<-w.done
	lines := make([]string, 0, len(w.spent))
	for k, d := range w.spent {
		lines = append(lines, fmt.Sprintf("WALL\t%d\t%s\t%s\t%s", d.Milliseconds(), k.test, k.state, k.calls))
	}
	slices.Sort(lines)
	fmt.Fprintln(out, strings.Join(lines, "\n"))
}

var (
	wallState = regexp.MustCompile(`^goroutine \d+ \[([^\],]+)`)
	wallTest  = regexp.MustCompile(`^Test\w*`)
)

func testStack(dump string) (state, calls, test string) {
	for g := range strings.SplitSeq(dump, "\n\n") {
		if !strings.Contains(g, "\ntesting.tRunner") {
			continue
		}
		lines := strings.Split(g, "\n")
		m := wallState.FindStringSubmatch(lines[0])
		if m == nil {
			continue
		}
		var frames []string
		name, parent := "", false
		for i := 1; i+1 < len(lines); i += 2 {
			fn := lines[i]
			if args := strings.LastIndex(fn, "("); args > 0 {
				fn = fn[:args]
			}
			fn = fn[strings.LastIndex(fn, "/")+1:]
			at, _, _ := strings.Cut(strings.TrimSpace(lines[i+1]), " +0x")
			switch {
			case fn == "testing.(*T).Run":
				parent = len(frames) == 0
			case strings.HasPrefix(fn, "tui."), strings.HasPrefix(fn, "tuie2e."):
				_, short, _ := strings.Cut(fn, ".")
				if t := wallTest.FindString(short); t != "" {
					name = t
				}
				frames = append(frames, short+"@"+filepath.Base(at))
			case strings.Contains(fn, "runCleanup"):
				frames = append(frames, "cleanup")
			case strings.HasPrefix(fn, "tuitest."), strings.HasPrefix(fn, "ptyproc."), strings.HasPrefix(fn, "exec."),
				strings.HasPrefix(fn, "time.Sleep"), strings.HasPrefix(fn, "testing.(*common).TempDir"), strings.HasPrefix(fn, "http."), strings.HasPrefix(fn, "os.RemoveAll"):
				frames = append(frames, fn)
			}
			if parent {
				break
			}
		}
		if parent {
			continue
		}
		slices.Reverse(frames)
		return m[1], strings.Join(frames, " > "), name
	}
	return "", "", ""
}
