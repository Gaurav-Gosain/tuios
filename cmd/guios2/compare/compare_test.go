package compare

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

type fakeVerbs struct {
	mu    sync.Mutex
	res   result
	calls []string
	keep  map[string]any
}

func (f *fakeVerbs) LongVerb(name string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	switch name {
	case "compare-fan":
		return json.Marshal(f.res)
	case "judge-fan":
		return json.Marshal(map[string]any{"judge_session": "fan-judge", "ready": true})
	case "keep-fan":
		f.keep = params
		return json.Marshal(map[string]any{"removed": []map[string]bool{{"removed": true}, {"removed": true}}, "left": 0})
	}
	return nil, nil
}

func (f *fakeVerbs) called(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == name {
			n++
		}
	}
	return n
}

func fixture() *fakeVerbs {
	files := func(paths ...string) []worktree.FileStat {
		var out []worktree.FileStat
		for i, p := range paths {
			out = append(out, worktree.FileStat{Path: p, Added: 10 + i, Removed: i})
		}
		return out
	}
	return &fakeVerbs{res: result{
		Group: "fan-retry-policy", FanID: "f1", RepoRoot: "/repo", Base: "main", Prompt: "Add a retry policy to the HTTP client with backoff.",
		Rows: []attempt{
			{Session: "retry", Branch: "fan/retry-a", Agent: "Claude", State: "done", Files: new(3), Added: new(84), Removed: new(12),
				FileList: files("client/retry.go", "client/client.go", "client/retry_test.go"), IgnoredHash: "a"},
			{Session: "retry-2", Branch: "fan/retry-b", Agent: "Codex", State: "done", Files: new(2), Added: new(51), Removed: new(4),
				FileList: files("client/backoff.go", "client/client.go"), IgnoredHash: "b", IgnoredCount: 2},
			{Session: "retry-3", Branch: "fan/retry-c", Agent: "Claude", State: "working", Files: new(0), FileList: nil, IgnoredHash: "c"},
		},
		Verdict: &verdict{Pick: "retry", Summary: "A covers the edge cases and adds tests.", Reasons: []string{"It has tests for the backoff.", "B retries on a 4xx status."}, Judge: "fan-judge", At: 1},
	}}
}

type hooks struct {
	went []string
	kept string
	shut int
}

func tester(t *testing.T, f *fakeVerbs, from string, dark bool) (*ui.Tester, *View, *hooks) {
	t.Helper()
	h := &hooks{}
	v := New(Options{Verbs: f, Session: from, OnGo: func(sess string) bool { h.went = append(h.went, sess); return true },
		OnClose: func() { h.shut++ }, OnKept: func(text, _ string) { h.kept = text }})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Radius(12), s.Background(theme.Pane)).Children(func() { v.View() })
		})
	}, 1100, 640, ui.TesterOptions{Dark: dark})
	return tt, v, h
}

func wait(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	for range 300 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s: %q", what, tt.Texts())
}

func TestShowsAttemptsAndVerdict(t *testing.T) {
	tt, v, h := tester(t, fixture(), "retry-2", true)
	defer tt.Close()
	wait(t, tt, "the attempts", func() bool { return tt.HasExactText("fan/retry-b") })
	for _, want := range []string{"fan/retry-a", "fan/retry-c", "The judge picks A, fan/retry-a", "Judge's pick", "fan-retry-policy from main", "client/backoff.go", "Working", "No changes yet."} {
		if !tt.HasExactText(want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}
	if f := v.focus.Peek(); f != 0 {
		t.Fatalf("focus %d: the verdict's pick takes the focus first", f)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !slices.Equal(h.went, []string{"retry-2"}) {
		t.Fatalf("Enter opened %q", h.went)
	}
	tt.Key(0, ui.KeyEscape)
	if h.shut != 1 {
		t.Fatal("Esc did not close the view")
	}
}

func TestKeepAsksThenKeeps(t *testing.T) {
	f := fixture()
	tt, v, h := tester(t, f, "retry", true)
	defer tt.Close()
	wait(t, tt, "the attempts", func() bool { return tt.HasExactText("fan/retry-a") })
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	wait(t, tt, "the warning", func() bool {
		return tt.HasText("Press Enter to keep A. This removes B, C.") && tt.HasText("deletes 2 files that Git ignores") && tt.HasExactText("keep attempt") && !tt.HasExactText("open pane") && !v.loading.Peek()
	})
	if f.called("keep-fan") != 0 {
		t.Fatal("the first Keep kept")
	}
	tt.Key(0, ui.KeyEnter)
	wait(t, tt, "the keep", func() bool { return h.kept != "" })
	if !strings.HasPrefix(h.kept, "Kept A, retry. Removed 2 other attempts.") {
		t.Fatalf("kept text %q", h.kept)
	}
	f.mu.Lock()
	sib := f.keep["siblings"].([]string)
	f.mu.Unlock()
	if !slices.Equal(sib, []string{"retry-2", "retry-3"}) {
		t.Fatalf("siblings %q", sib)
	}
}

func TestKeepStopsWhenAttemptsChange(t *testing.T) {
	f := fixture()
	tt, v, h := tester(t, f, "retry", true)
	defer tt.Close()
	wait(t, tt, "the attempts", func() bool { return tt.HasExactText("fan/retry-a") })
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	wait(t, tt, "the warning", func() bool { return tt.HasText("Press Enter to keep A.") && !v.loading.Peek() })
	f.mu.Lock()
	f.res.Rows[1].IgnoredHash = "changed"
	f.mu.Unlock()
	tt.Key(0, ui.KeyEnter)
	wait(t, tt, "the note", func() bool { return tt.HasText("The attempts changed after the last read.") })
	if f.called("keep-fan") != 0 || h.kept != "" {
		t.Fatal("Keep kept after the attempts changed")
	}
}

func TestNothingToKeepWhileWorking(t *testing.T) {
	f := fixture()
	f.res.Verdict = nil
	tt, _, _ := tester(t, f, "retry-3", true)
	defer tt.Close()
	wait(t, tt, "the attempts", func() bool { return tt.HasExactText("fan/retry-c") })
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	wait(t, tt, "the note", func() bool { return tt.HasText("C has nothing to keep yet.") })
}

func TestJudgeAsksThenStarts(t *testing.T) {
	f := fixture()
	tt, _, _ := tester(t, f, "retry", true)
	defer tt.Close()
	wait(t, tt, "the attempts", func() bool { return tt.HasExactText("fan/retry-a") })
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyJ)
	wait(t, tt, "the question", func() bool { return tt.HasText("Start a judge that reads the attempts?") })
	tt.Key(0, ui.KeyEnter)
	wait(t, tt, "the judge", func() bool { return tt.HasText("A judge reads the attempts in fan-judge.") })
	if f.called("judge-fan") != 1 {
		t.Fatal("no judge-fan call")
	}
}

func TestFrames(t *testing.T) {
	out := os.Getenv("GUIOS2_FRAMES")
	if out == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		tt, _, _ := tester(t, fixture(), "retry", dark)
		tt.SetScale(2)
		wait(t, tt, "the attempts", func() bool { return tt.HasExactText("fan/retry-b") })
		tt.Key(ui.Ctrl|ui.Alt, ui.KeyK)
		wait(t, tt, "the warning", func() bool { return tt.HasText("Press Enter to keep A.") })
		tt.MoveTo(ui.Point{X: 1000, Y: 10})
		for range 20 {
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
		}
		name := "compare-light.png"
		if dark {
			name = "compare-dark.png"
		}
		fh, err := os.Create(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(fh, tt.Image()); err != nil {
			t.Fatal(err)
		}
		fh.Close()
		tt.Close()
	}
}
