package phone

import (
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type endingPane struct {
	typedPane
	ended   bool
	changed func()
}

func (p *endingPane) Closed() bool { return p.ended }

type shellsBackend struct {
	artBackend
	ws    []dc.WindowRow
	may   map[string]bool
	panes map[string]*endingPane
}

func inShells(names ...string) *shellsBackend {
	b := &shellsBackend{panes: map[string]*endingPane{}}
	for _, n := range names {
		b.ws = append(b.ws, dc.WindowRow{ID: n, DisplayName: n})
	}
	return b
}

func (b *shellsBackend) Snapshot() Snapshot {
	m := Machine{Name: "m", Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{Up: true, Opened: 1, Read: 1, Sessions: []dc.SessionRow{{Name: "s"}}}}
	if b.may != nil {
		m.Rights = Rights{May: b.may}
	}
	return Snapshot{Machines: []Machine{m}, Keyboard: true}
}

func (b *shellsBackend) Windows(string, string) ([]dc.WindowRow, error) { return b.ws, nil }

func (b *shellsBackend) OpenPane(_, _, window string, changed func()) Pane {
	p := &endingPane{typedPane: typedPane{artPane: artPane{termview.New(40, 12, termview.Palette{}, nil)}}, changed: changed}
	b.panes[window] = p
	return p
}

func openShells(t *testing.T, b *shellsBackend) (*App, *ui.Tester) {
	t.Helper()
	r := onePane(b.ws[0].ID)
	r.Window, r.Title = b.ws[0].ID, b.ws[0].DisplayName
	a, tt := openWith(t, b, r, nil, 1376, 1032, 1)
	for range 200 {
		if frames(tt); !slices.ContainsFunc(b.ws, func(w dc.WindowRow) bool { return b.panes[w.ID] == nil }) {
			return a, tt
		}
		runtime.Gosched()
	}
	t.Fatalf("not all of the %d panes show", len(b.ws))
	return nil, nil
}

func (a *App) paneNow() string {
	st := a.stageOf(onePane("one"))
	return a.paneIn(st, a.panes(st))
}

// TestTypingGoesOnAfterAPaneCloses: when the pane in use goes, the next keys
// reach the one that takes its place, with no touch in between.
func TestTypingGoesOnAfterAPaneCloses(t *testing.T) {
	for name, end := range map[string]func(a *App, b *shellsBackend){
		"the person closes it": func(a *App, _ *shellsBackend) { a.closePane(onePane("one")) },
		"its program ends": func(_ *App, b *shellsBackend) {
			b.panes["one"].ended = true
			b.panes["one"].changed()
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := inShells("one", "two")
			a, tt := openShells(t, b)
			tt.Type("a")
			end(a, b)
			for range 200 {
				if frames(tt); a.paneNow() == "two" {
					break
				}
				runtime.Gosched()
			}
			if now := a.paneNow(); now != "two" {
				t.Fatalf("the pane in use is %q", now)
			}
			tt.Type("b")
			frames(tt)
			if one, two := b.panes["one"].got, b.panes["two"].got; one != "a" || two != "b" {
				t.Fatalf("the first pane got %q and the next one %q", one, two)
			}
		})
	}
}

// TestLastTextOfAnEndedPaneStays: a device that may not close panes keeps one
// whose program ended, to read it.
func TestLastTextOfAnEndedPaneStays(t *testing.T) {
	b := inShells("one", "two")
	b.may = map[string]bool{"list": true, "write": false}
	a, tt := openShells(t, b)
	b.panes["one"].ended = true
	b.panes["one"].changed()
	frames(tt)
	if now := a.paneNow(); now != "one" {
		t.Fatalf("the pane in use is %q", now)
	}
}

// TestNextPaneByKeys: the keys for the next pane go through the panes on the
// screen and come round.
func TestNextPaneByKeys(t *testing.T) {
	a, tt := openShells(t, inShells("one", "two", "three"))
	for _, want := range []string{"two", "three", "one"} {
		a.runAction(onePane("one"), actionNextWindow)
		frames(tt)
		if now := a.paneNow(); now != want {
			t.Fatalf("the pane in use is %q, want %q", now, want)
		}
	}
}

// TestPaneNames: a pane without a name of its own is called by its program, or
// by its folder. Two alike get a number, and no id shows.
func TestPaneNames(t *testing.T) {
	id := func(n string) string { return n + "acbd6aa-1111" }
	b := &shellsBackend{ws: []dc.WindowRow{
		{ID: id("1"), Title: "Terminal 1acbd6aa", DisplayName: "Terminal 1acbd6aa", Foreground: "/usr/bin/vim notes/a.md", Cwd: "/home/me/src"},
		{ID: id("2"), Title: "Terminal 2acbd6aa", Foreground: "-zsh", Cwd: "/home/me/src/"},
		{ID: id("3"), Foreground: "fish", Cwd: "/home/me/src"},
		{ID: id("4"), Cwd: "/home/me"},
		{ID: id("5"), Cwd: "/"},
		{ID: id("6")},
		{ID: id("7"), DisplayName: "api"},
		{ID: id("8"), Title: "api"},
		{ID: id("9"), Foreground: "api"},
	}}
	ws, _ := New(b, Hooks{}, Settings{}).windowsOf("m", "s", true)
	for i, want := range []string{"vim", "src", "src 2", "~", "/", "Shell", "api", "api", "api 3"} {
		if got := windowTitle(ws[i]); got != want {
			t.Errorf("pane %d is called %q, want %q", i+1, got, want)
		}
	}
	if b.ws[0].DisplayName != "Terminal 1acbd6aa" {
		t.Error("the names changed the rows of the backend")
	}
}

// TestNoIDOnTheScreen: no name that tuios makes from an id shows.
func TestNoIDOnTheScreen(t *testing.T) {
	b := inShells()
	b.ws = []dc.WindowRow{{ID: "9acbd6aa-1", Title: "Terminal 9acbd6aa", Cwd: "/home/me/web"}, {ID: "8acbd6aa-1", Title: "Terminal 8acbd6aa", Cwd: "/home/me/web"}}
	_, tt := openShells(t, b)
	if all := strings.Join(tt.Texts(), "\n"); strings.Contains(all, "acbd6aa") || !strings.Contains(all, "web 2") {
		t.Errorf("the screen shows %q", all)
	}
}

// TestPaneNameIsNoID: a pane that is not read yet, or that has an agent without
// a name of its own, is not called by its id.
func TestPaneNameIsNoID(t *testing.T) {
	b := inShells()
	b.ws = []dc.WindowRow{{ID: "9acbd6aa-1", Title: "Terminal 9acbd6aa"}}
	a, _ := openShells(t, b)
	r := Route{Kind: routePane, Machine: "m", Session: "other", Window: "8acbd6aa-1", Title: "Terminal 8acbd6aa"}
	if got := a.paneName(r); got != "Shell" {
		t.Errorf("the pane is called %q", got)
	}
}

// TestThePageHasTheNameOfItsPane: the name that a screen reader says is the name
// of the pane on the screen, also when the person goes to another one.
func TestThePageHasTheNameOfItsPane(t *testing.T) {
	b := inShells()
	b.ws = []dc.WindowRow{{ID: "w1", Title: "build"}, {ID: "w2", Title: "logs"}}
	a, tt := openShells(t, b)
	st := a.stageOf(onePane("w1"))
	for _, want := range []struct{ pane, name string }{{"w2", "logs"}, {"w1", "build"}} {
		a.choosePane(st.route(want.pane))
		tt.Advance(time.Second)
		if got := a.routers[a.tab.Peek()].Title(); got != want.name {
			t.Errorf("with %s on the screen the page is called %q", want.name, got)
		}
	}
}

type exitBackend struct {
	*shellsBackend
	closed  []string
	changed bool
	reads   int
}

func (b *exitBackend) Windows(_, _ string) ([]dc.WindowRow, error) {
	b.reads++
	ws := slices.Clone(b.ws)
	if b.changed && b.reads > 1 {
		ws[0].PTY = "new"
	}
	return ws, nil
}

func (b *exitBackend) Do(_ string, verb string, params map[string]any) (map[string]any, error) {
	return nil, b.CallAs(Target{}, verb, params, nil)
}

func (b *exitBackend) CallAs(_ Target, verb string, params map[string]any, _ any) error {
	if verb == "close-window" {
		id, _ := params["window"].(string)
		b.closed = append(b.closed, id)
	}
	return nil
}

func TestRefreshClosesOnlyTheEndedPane(t *testing.T) {
	for _, mode := range []string{"ended", "keep", "read only", "still running", "replaced"} {
		t.Run(mode, WithWorkers(func(t *testing.T) {
			b := &exitBackend{shellsBackend: inShells("one", "two", "other")}
			b.changed = mode == "replaced"
			b.ws[0].PTY = "shell"
			b.ws[2].PTY = "other"
			b.ws[0].Exited = mode != "still running"
			b.ws[0].KeepOpen = mode == "keep"
			b.ws[2].Exited = true
			if mode == "read only" {
				b.may = map[string]bool{"list": true, "write": false}
			}
			a := New(b, Hooks{}, Settings{})
			st := a.stageOf(onePane("one"))
			st.ws, st.pane = b.ws, "one"
			done := make(chan struct{})
			post := func(func()) { close(done) }
			a.post.Store(&post)
			if mode == "ended" && a.paneNow() != "two" {
				t.Fatal("the next pane must already be visible")
			}
			a.readStage(st)
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("the pane list did not arrive")
			}
			var want []string
			if mode == "ended" {
				want = []string{"one"}
			}
			if !slices.Equal(b.closed, want) {
				t.Fatalf("closed %v, want %v", b.closed, want)
			}
		}))
	}
}

// TestTrayAboveKeyboard checks the layout seen while the old layer is still
// below the keyboard. Opening a dialog here takes focus away from the pane.
func TestTrayAboveKeyboard(t *testing.T) {
	a := New(&artBackend{}, Hooks{}, Settings{OnlyTerminals: true})
	r := onePane("build")
	var b *barView
	tt := ui.NewTester(func() {
		c := ui.Current()
		layer := func(y float32) *paneView {
			return &paneView{r: r, layer: ui.Box().Style(s.Position(s.Absolute), s.Top(y), s.Width(896), s.Height(240))}
		}
		active, old := layer(132), layer(436)
		active.layer.Size()
		old.layer.Size()
		a.term.open[r.key()] = &openPane{views: []*paneView{active, old}}
		a.term.typing = active
		b = &barView{a: a, win: c.Size(), safe: c.SafeArea(), at: ui.NewMemo(func() barAt { return barAt{r, true} }), size: ui.NewSignal(ui.Size{Width: 896, Height: 44}), scale: func() float32 { return 1 }}
	}, 1024, 768)
	defer tt.Close()
	tt.SetInsets(24, 0, 312, 0)
	tt.Advance(time.Second)
	if top := b.paneTop(); top != 132 {
		t.Fatalf("the active pane starts at 132, got %g", top)
	}
	a.term.typing = nil
	if top := b.paneTop(); top >= b.keysTop() {
		t.Fatalf("the layer at %g is below the keys at %g", top, b.keysTop())
	}
}

func TestOpenBeforePaneListArrives(t *testing.T) {
	for _, w := range []float32{393, 1024} {
		b := inShells("one", "two")
		b.ws[0].Workspace, b.ws[1].Workspace = 1, 2
		a, tt := openWith(t, b, onePane("one"), nil, w, 820, 1)
		st := a.stageOf(onePane("one"))
		Until(t, tt, "the initial pane list", func() bool { return st.loaded && !st.busy })
		st.busy = true
		st.ws = slices.Clone(b.ws)
		r := onePane("new")
		r.Window = "new"
		a.Open(r, true)
		frames(tt)
		if tt.HasText("Workspace 0") {
			t.Error("the page shows an unknown workspace as Workspace 0")
		}
		tt.Key(ui.Ctrl, ui.KeyD)
		if p := b.panes["one"]; p != nil && p.got != "" {
			t.Errorf("at width %.0f, the previous pane received %q", w, p.got)
		}
		if p := b.panes["new"]; p == nil || p.got != "\x04" {
			t.Errorf("at width %.0f, the new pane did not receive Ctrl+D", w)
		}
	}
}
