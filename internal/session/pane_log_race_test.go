package session

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestPipePaneReplaceKeepsOnePipe: two pipe-pane calls on a pane that has a
// pipe both see the old pipe and wait for it to end. The caller that takes
// the lock second must not overwrite the pipe the first one started, which
// would leave that pipe running where stop-pipe-pane and list-pipe-panes
// cannot reach it. testHookPipeReplace holds both callers until each has seen
// the old pipe, so the race happens on every run.
//
// Negative control: put back the single check verbPipePane had. The file pipe
// replace then fails as busy, and the input command keeps two pipes running.
func TestPipePaneReplaceKeepsOnePipe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		params func(dir, name string) map[string]any
	}{
		{"file", func(dir, name string) map[string]any { return map[string]any{"out": filepath.Join(dir, name)} }},
		{"input command", func(_, _ string) map[string]any { return map[string]any{"command": "sleep 60", "input": true} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := startTestDaemon(t)
			_, win, _ := twoWindowSession(t, d, "work")
			dir := t.TempDir()
			pipe := func(name string) error {
				p := tc.params(dir, name)
				p["session"], p["window"] = "work", win
				if _, verr := d.verbPipePane(&connState{}, mustJSON(p)); verr != nil {
					return verr
				}
				return nil
			}
			if err := pipe("first.log"); err != nil {
				t.Fatalf("start the first pipe: %v", err)
			}

			var arrived sync.WaitGroup
			arrived.Add(2)
			var calls atomic.Int32
			testHookPipeReplace = func() {
				if calls.Add(1) <= 2 {
					arrived.Done()
					arrived.Wait()
				}
			}
			errs := make(chan error, 2)
			for _, name := range []string{"second.log", "third.log"} {
				go func() { errs <- pipe(name) }()
			}
			for range 2 {
				if err := <-errs; err != nil {
					t.Fatalf("replace the pipe: %v", err)
				}
			}
			testHookPipeReplace = nil

			running := func() int {
				buf := make([]byte, 1<<20)
				return strings.Count(string(buf[:runtime.Stack(buf, true)]), "session.(*panePipe).run(")
			}
			eventually(t, "one pane pipe left running", 15*time.Second, func() bool { return running() == 1 })
			list, verr := d.verbListPipePanes(nil, nil)
			if verr != nil {
				t.Fatalf("list-pipe-panes: %v", verr)
			}
			if n := len(list.(map[string]any)["pipes"].([]map[string]any)); n != 1 {
				t.Fatalf("list-pipe-panes shows %d pipes, want 1", n)
			}
			d.stopPipes("test")
		})
	}
}

func TestPaneLogsCannotShareFiles(t *testing.T) {
	d, _ := startTestDaemon(t)
	_, a, b := twoWindowSession(t, d, "work")
	defer d.stopPipes("test")
	dir := t.TempDir()
	start := func(win, path string) *verbError {
		_, err := d.verbPipePane(&connState{}, mustJSON(map[string]any{"session": "work", "window": win, "out": filepath.Join(dir, path), "keep": 2}))
		return err
	}
	if err := start(a, "shared.log"); err != nil {
		t.Fatal(err)
	}
	if err := start(b, "other.log.2"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ win, path string }{
		{b, "shared.log"}, {b, "shared.log.1"}, {b, "shared.log.2"}, {a, "other.log"},
	} {
		if err := start(tc.win, tc.path); err == nil || err.Code != ErrVerbBusy {
			t.Errorf("start %s: got %v, want busy", tc.path, err)
		}
	}
	list, err := d.verbListPipePanes(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{a: filepath.Join(dir, "shared.log"), b: filepath.Join(dir, "other.log.2")}
	for _, row := range list.(map[string]any)["pipes"].([]map[string]any) {
		win := row["window"].(string)
		if row["path"] != want[win] {
			t.Errorf("log of %s changed to %v", win, row["path"])
		}
		delete(want, win)
	}
	if len(want) != 0 {
		t.Errorf("missing logs: %v", want)
	}
}
