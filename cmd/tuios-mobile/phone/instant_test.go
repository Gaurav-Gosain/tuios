package phone

import (
	"errors"
	"io"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type slowShells struct {
	*shellsBackend
	mu      sync.Mutex
	tree    *Tree
	request chan map[string]any
	reply   chan error
}

func (b *slowShells) Windows(string, string) ([]dc.WindowRow, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.ws), nil
}

func (b *slowShells) Layout(string, string) (*Tree, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cloneLayout(b.tree), nil
}

func (b *slowShells) Do(_, verb string, args map[string]any) (map[string]any, error) {
	b.request <- args
	if err := <-b.reply; err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	id := itoa(len(b.ws) + 1)
	space, _ := args["workspace"].(int)
	if space == 0 {
		space = 1
	}
	b.ws = append(b.ws, dc.WindowRow{ID: id, Workspace: space, DisplayName: "Shell"})
	if verb == "split-window" {
		b.tree = b.tree.Beside(id, args["window"].(string), arrange.Side(args["side"].(string)))
	} else {
		b.tree = b.tree.With(id)
	}
	return map[string]any{"window_id": id}, nil
}

func waitStage(t *testing.T, tt *ui.Tester, ready func() bool) {
	t.Helper()
	for range 300 {
		frames(tt)
		if ready() {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("stage did not settle: %q", tt.Texts())
}

func slowStage(t *testing.T) (*App, *ui.Tester, *slowShells, *stage) {
	t.Helper()
	b := &slowShells{shellsBackend: inShells("one"), tree: &Tree{Pane: "one"}, request: make(chan map[string]any, 4), reply: make(chan error, 4)}
	b.ws[0].Workspace = 1
	a, tt := openWith(t, b, onePane("one"), nil, 1024, 768, 1)
	st := a.stageOf(onePane("one"))
	waitStage(t, tt, func() bool { return st.loaded && st.tree != nil })
	tt.Advance(time.Second)
	frames(tt)
	return a, tt, b, st
}

func TestInstantSplitAndHandoff(t *testing.T) {
	a, tt, b, st := slowStage(t)
	v := a.viewOf(t, onePane("one"))
	before, cell := v.box.Bounds().W, v.ps.cellW
	a.splitPane(onePane("one"), arrange.Right)
	tt.Frame()
	if width := v.box.Bounds().W; width >= before || width < before*0.55 {
		t.Fatalf("first frame width %v from %v", width, before)
	}
	if !provisional(st.pane) || len(b.panes) != 1 {
		t.Fatalf("opened a stream for %q", st.pane)
	}
	early := a.viewOf(t, st.route(st.pane))
	tt.Type("abc")
	early.InsertText("\n", false, 0, 0)
	frames(tt)
	if v.ps.cellW != cell {
		t.Fatalf("the old grid stretched from %g to %g, size %g, %g", cell, v.ps.cellW, v.faces.size, v.ps.gridSize)
	}
	if b.panes["one"].got != "" {
		t.Fatal("typed into previous pane")
	}
	b.reply <- nil
	waitStage(t, tt, func() bool { return st.pane == "2" })
	if a.viewOf(t, st.route("2")) != early {
		t.Fatal("replaced the view at handoff")
	}
	tt.Type("def")
	frames(tt)
	if got := b.panes["2"].got; got != "abc\rdef" {
		t.Fatalf("input %q", got)
	}
}

func TestInstantRefusalAndLostReply(t *testing.T) {
	for _, err := range []error{errors.New("No room"), io.ErrUnexpectedEOF} {
		t.Run(err.Error(), func(t *testing.T) {
			a, tt, b, st := slowStage(t)
			a.newPane(st.at)
			frames(tt)
			tt.Type("keep")
			b.reply <- err
			waitStage(t, tt, func() bool { return len(st.pending) == 0 && st.pane == "one" && len(st.saved) == 1 })
			if string(st.saved[0]) != "keep" || len(b.panes) != 1 || len(st.ws) != 1 {
				t.Fatal("wrong pane or lost input")
			}
			if !tt.HasText("The pane did not open: " + refusedWords("desk", "write", err)) {
				t.Fatalf("missing reason: %q", tt.Texts())
			}
			if err := tt.Click("Open and send"); err != nil {
				t.Fatal(err)
			}
			b.reply <- nil
			waitStage(t, tt, func() bool { return b.panes["2"] != nil })
			if b.panes["2"].got != "keep" || len(st.saved) != 0 {
				t.Fatal("retry lost or duplicated input")
			}
		})
	}
}

func TestInstantDependentSplit(t *testing.T) {
	a, tt, b, st := slowStage(t)
	a.splitPane(onePane("one"), arrange.Right)
	frames(tt)
	tt.Type("first")
	a.splitPane(st.route(st.pane), arrange.Down)
	frames(tt)
	tt.Type("second")
	if len(st.ws) != 3 {
		t.Fatal("second split waited")
	}
	b.reply <- nil
	waitStage(t, tt, func() bool { return len(b.request) == 2 })
	<-b.request
	if got := (<-b.request)["window"]; got != "2" {
		t.Fatalf("sent local id %v", got)
	}
	b.reply <- nil
	waitStage(t, tt, func() bool { return len(st.pending) == 0 })
	if st.pane != "3" || b.panes["2"].got != "first" || b.panes["3"].got != "second" {
		t.Fatal("wrong destination")
	}
}

func TestInstantConflict(t *testing.T) {
	a, tt, b, st := slowStage(t)
	a.splitPane(onePane("one"), arrange.Right)
	frames(tt)
	a.choosePane(onePane("one"))
	b.reply <- nil
	waitStage(t, tt, func() bool { return st.loaded && len(st.pending) == 0 && !st.busy })
	b.mu.Lock()
	b.tree = b.tree.Swap("one", "2")
	b.mu.Unlock()
	a.readStage(st)
	waitStage(t, tt, func() bool { return st.tree.A != nil && st.tree.A.Pane == "2" })
	if st.pane != "one" || len(st.ws) != 2 {
		t.Fatal("late reply stole focus or repeated the split")
	}
}

func TestSplitFrames(t *testing.T) {
	for _, side := range []arrange.Side{arrange.Right, arrange.Down} {
		t.Run(string(side), func(t *testing.T) {
			a, tt, b, st := slowStage(t)
			start := tt.Now()
			a.splitPane(onePane("one"), side)
			defer func() { b.reply <- nil; waitStage(t, tt, func() bool { return len(st.pending) == 0 }) }()
			var times []time.Duration
			var worst, last time.Duration
			for {
				before := tt.Stats().Frames
				begin := time.Now()
				tt.Frame()
				elapsed := time.Since(begin)
				if tt.Stats().Frames > before {
					times = append(times, elapsed)
					worst = max(worst, elapsed)
					last = tt.Now().Sub(start)
				}
				if !tt.FrameRequested() {
					break
				}
				if tt.Now().Sub(start) > 144*time.Millisecond {
					t.Fatalf("split still moving after %v", tt.Now().Sub(start))
				}
			}
			t.Logf("%d frames in %v virtual time, slowest %v, frame times %v", len(times), last, worst, times)
			if !provisional(st.pane) || len(times) < 2 {
				t.Fatal("missed the opening transition")
			}
		})
	}
}

func TestSplitTypingKeepsGridAndModifiers(t *testing.T) {
	a, tt, b, st := slowStage(t)
	a.splitPane(onePane("one"), arrange.Right)
	tt.Advance(time.Second)
	early := a.viewOf(t, st.route(st.pane))
	before := early.box.Bounds()
	tt.Type("a")
	frames(tt)
	if got := early.box.Bounds(); got != before {
		t.Errorf("typing moved the grid from %v to %v", before, got)
	}
	a.pressNamed(early.r, "modifier:ctrl")
	a.pressNamed(early.r, "modifier:ctrl")
	a.pressNamed(early.r, "modifier:alt")
	tt.Frame()
	b.reply <- nil
	waitStage(t, tt, func() bool { return st.pane == "2" })
	term := early.p.Term()
	if term.Locked() != termview.ModCtrl || term.Latched() != termview.ModCtrl|termview.ModAlt {
		t.Errorf("lost modifiers on connection: latched %v locked %v", term.Latched(), term.Locked())
	}
	_, _ = term.Write([]byte("$ "))
	early.p.check()
	frames(tt)
	if got := early.box.Bounds(); got != before {
		t.Errorf("the first output moved the grid from %v to %v", before, got)
	}
}
