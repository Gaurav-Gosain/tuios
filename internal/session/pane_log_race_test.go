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
