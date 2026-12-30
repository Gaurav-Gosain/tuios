//go:build linux || darwin

package main

import (
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/sidebar"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func benchMockState() *proto.State {
	p1 := proto.Pane{ID: "p1", Title: "Shell", Process: "zsh", Shell: "zsh", Dir: "/src/rillmap", Status: proto.Idle}
	p2 := proto.Pane{ID: "p2", Title: "Tile cache", Process: "claude", Agent: "claude", Dir: "/src/rillmap", Status: proto.Working}
	p3 := proto.Pane{ID: "p3", Title: "Server", Process: "server", Dir: "/src/rillmap", Status: proto.Idle}
	lay := &proto.Layout{
		Row: true, Ratio: 0.55,
		A: &proto.Layout{Pane: "p1"},
		B: &proto.Layout{Row: false, Ratio: 0.5, A: &proto.Layout{Pane: "p2"}, B: &proto.Layout{Pane: "p3"}},
	}
	return &proto.State{
		Viewed: "s0",
		Sessions: []proto.Session{
			{
				ID: "s0", Name: "Rillmap", Project: "rillmap", Workspace: 1, Focus: "p1",
				Workspaces: []proto.Workspace{
					{N: 1, Name: "Build", Panes: 3, PaneIDs: []string{"p1", "p2", "p3"}, Focus: "p1", Layout: lay},
					{N: 2, Name: "Preview", Panes: 2, PaneIDs: []string{"p4", "p5"}},
					{N: 3, Name: "Docs", Panes: 1, PaneIDs: []string{"p6"}},
				},
				Panes:  []proto.Pane{p1, p2, p3},
				Pane:   p1,
				Layout: lay,
			},
		},
	}
}

func newBenchWindow() (*ui.Tester, *store.Store, *palette.Palette, *agents.Controller) {
	st := store.New(nil)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	st.Apply(benchMockState())
	cfg := config.DefaultConfig()
	reg := actions.NewRegistry()
	pal := palette.New(st, reg, func() *config.UserConfig { return cfg })
	ag := agents.New("This Mac", func(fn func()) { fn() })
	sb := sidebar.New(st, sidebar.Options{
		Machine: "This Mac", Search: pal.Show, InboxCount: ag.NeedsCount,
		Agents: func() { ag.Open.Set(!ag.Open.Peek()) }, AgentsOpen: ag.Open,
		ShowWorkspaceMaps: true,
	})
	sh := shell.New(st, shell.Options{
		Sidebar: sb.View, Workspaces: func(st *store.Store) { workspaces.Control(st, workspaces.Options{}) },
		ModeActive: ag.Open.Get, ModeTopBar: func() { ag.TopBar(st) }, ModeView: ag.View, StageActions: true,
	})
	tt := ui.NewTesterWith(func() {
		sh.View()
		pal.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	return tt, st, pal, ag
}

func TestBenchOpening(t *testing.T) {
	slot.Register(slot.Terminal, nil)
	slot.Register(slot.Browser, nil)
	warmTT, _, _, warmAG := newBenchWindow()
	warmTT.Frame()
	warmTT.Close()
	warmAG.Close()

	const runs = 10
	var totalDur time.Duration
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range runs {
		t0 := time.Now()
		tt, _, _, ag := newBenchWindow()
		tt.Frame()
		totalDur += time.Since(t0)
		tt.Close()
		ag.Close()
	}
	runtime.ReadMemStats(&after)
	ms := float64(totalDur.Microseconds()) / 1000.0 / runs
	kb := float64(after.TotalAlloc-before.TotalAlloc) / 1024.0 / runs
	t.Logf("guios2_opening: %.2f ms/open, %.1f KB/open (heap_alloc=%.1f KB)", ms, kb, float64(after.Alloc)/1024.0)
}

func TestBenchOpeningPairs(t *testing.T) {
	t.Cleanup(func() {
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})
	runOne := func(eager bool) (time.Duration, uint64) {
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		t0 := time.Now()
		a := newApp(appOptions{
			Prefs:     testPrefs(),
			Config:    config.DefaultConfig(),
			LocalName: "This Mac",
			Quit:      func() {},
		})
		a.st.Conn.Set(store.Conn{Phase: store.Connected})
		a.st.Apply(benchMockState())
		slot.Register(slot.Terminal, nil)
		if eager {
			_ = a.Files()
			_ = a.Review()
		}
		tt := ui.NewTesterWith(func() {
			theme.Apply()
			a.View()
		}, 1440, 900, ui.TesterOptions{Dark: true})
		tt.Frame()
		dur := time.Since(t0)
		runtime.ReadMemStats(&after)
		tt.Close()
		a.Detach()
		return dur, after.TotalAlloc - before.TotalAlloc
	}

	_, _ = runOne(false)

	const pairs = 5
	var lazySum, eagerSum time.Duration
	var lazyKB, eagerKB float64
	for i := range pairs {
		var ld, ed time.Duration
		var lb, eb uint64
		if i%2 == 0 {
			ed, eb = runOne(true)
			ld, lb = runOne(false)
		} else {
			ld, lb = runOne(false)
			ed, eb = runOne(true)
		}
		lazySum += ld
		eagerSum += ed
		lazyKB += float64(lb) / 1024.0
		eagerKB += float64(eb) / 1024.0
		t.Logf("pair %d: lazy=%.2f ms (%.1f KB)  eager=%.2f ms (%.1f KB)",
			i+1, float64(ld.Microseconds())/1000.0, float64(lb)/1024.0,
			float64(ed.Microseconds())/1000.0, float64(eb)/1024.0)
	}
	lazyAvg := float64(lazySum.Microseconds()) / 1000.0 / pairs
	eagerAvg := float64(eagerSum.Microseconds()) / 1000.0 / pairs
	t.Logf("guios2_app_opening_pairs: lazy=%.2f ms (%.1f KB), eager=%.2f ms (%.1f KB)",
		lazyAvg, lazyKB/pairs, eagerAvg, eagerKB/pairs)
}

type echoPipe struct {
	r  *io.PipeReader
	w  *io.PipeWriter
	in *io.PipeWriter
}

func newEchoPipe() *echoPipe {
	pr, pw := io.Pipe()
	return &echoPipe{r: pr, w: pw, in: pw}
}

func (e *echoPipe) Read(p []byte) (int, error)  { return e.r.Read(p) }
func (e *echoPipe) Write(p []byte) (int, error) { return e.in.Write(p) }
func (e *echoPipe) Close() error {
	_ = e.w.Close()
	return e.r.Close()
}

func TestBenchTyping(t *testing.T) {
	pipe := newEchoPipe()
	t.Cleanup(func() { _ = pipe.Close() })
	set := settings.Default()
	l, d := term.Themes("", "")
	tm, err := terminal.New(terminal.Options{
		Font:      term.Font(set),
		Theme:     l,
		DarkTheme: d,
		Conn:      pipe,
	})
	if err != nil {
		t.Fatalf("terminal.New: %v", err)
	}
	tm.Resize(100, 32)
	t.Cleanup(func() { _ = tm.Close() })

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Pane)).Children(func() {
			terminal.View(tm).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	}, 900, 600, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()

	const keysN = 50
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	t0 := time.Now()
	for i := range keysN {
		ch := string(rune('a' + (i % 26)))
		_, _ = pipe.in.Write([]byte(ch))
		tt.Frame()
	}
	dur := time.Since(t0)
	runtime.ReadMemStats(&after)
	us := float64(dur.Microseconds()) / keysN
	kb := float64(after.TotalAlloc-before.TotalAlloc) / 1024.0 / keysN
	t.Logf("guios2_typing: %.1f us/keystroke, %.1f KB/keystroke (heap_alloc=%.1f KB)", us, kb, float64(after.Alloc)/1024.0)
}

func TestBenchScrollFlood(t *testing.T) {
	pipe := newEchoPipe()
	t.Cleanup(func() { _ = pipe.Close() })
	set := settings.Default()
	l, d := term.Themes("", "")
	tm, err := terminal.New(terminal.Options{
		Font:       term.Font(set),
		Theme:      l,
		DarkTheme:  d,
		Conn:       pipe,
		Scrollback: 10 << 20,
	})
	if err != nil {
		t.Fatalf("terminal.New: %v", err)
	}
	tm.Resize(120, 36)
	t.Cleanup(func() { _ = tm.Close() })

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Pane)).Children(func() {
			terminal.View(tm).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	}, 900, 700, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()

	var flood strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&flood, "14:32:%02d GET /tiles/12/%d/%d.png 200 %d ms cache=hit\r\n", i%60, i, i%32, i%15)
	}
	floodBytes := []byte(flood.String())
	tFlood := time.Now()
	go func() { _, _ = pipe.in.Write(floodBytes) }()
	tk := time.NewTicker(10 * time.Millisecond)
	for range 12 {
		<-tk.C
		tt.Frame()
	}
	tk.Stop()
	floodMs := float64(time.Since(tFlood).Microseconds()) / 1000.0

	const frames = 20
	runtime.GC()
	var beforeTerm, afterTerm runtime.MemStats
	runtime.ReadMemStats(&beforeTerm)
	tTermScroll := time.Now()
	for range frames {
		tt.Scroll(ui.Point{X: 450, Y: 350}, 0, -60)
		tt.Frame()
	}
	termScrollMs := float64(time.Since(tTermScroll).Microseconds()) / 1000.0 / frames
	runtime.ReadMemStats(&afterTerm)
	termScrollKB := float64(afterTerm.TotalAlloc-beforeTerm.TotalAlloc) / 1024.0 / frames

	rows := make([]string, 5000)
	for i := range rows {
		rows[i] = fmt.Sprintf("func g%d(x int) int { return (x+3)*%d + len(\"line %d\") }", i+1, i+1, i+1)
	}
	sig := ui.NewSignalFunc(rows, func(a, b []string) bool { return len(a) == len(b) })
	var listEl *ui.ListElement[string, string]
	ttList := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		listEl = ui.List(sig, func(x string) string { return x }, func(x string, _ ui.ListRow) {
			ui.Text(x).Style(s.Height(20), s.FontSize(12), s.SingleLine(true), s.TextColor(theme.Text))
		}).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 900, 700, ui.TesterOptions{Dark: true})
	t.Cleanup(ttList.Close)
	for range 4 {
		ttList.Frame()
	}
	runtime.GC()
	var beforeList, afterList runtime.MemStats
	runtime.ReadMemStats(&beforeList)
	tListScroll := time.Now()
	for i := range frames {
		listEl.ScrollTo((i+1)*200, s.Start)
		ttList.Frame()
	}
	listScrollMs := float64(time.Since(tListScroll).Microseconds()) / 1000.0 / frames
	runtime.ReadMemStats(&afterList)
	listScrollKB := float64(afterList.TotalAlloc-beforeList.TotalAlloc) / 1024.0 / frames

	t.Logf("guios2_term_flood_5000: ingest=%.1f ms, scroll=%.2f ms/frame, %.1f KB/frame (heap=%.1f KB)",
		floodMs, termScrollMs, termScrollKB, float64(afterTerm.Alloc)/1024.0)
	t.Logf("guios2_list_scroll_5000: %.2f ms/frame, %.1f KB/frame (heap=%.1f KB)",
		listScrollMs, listScrollKB, float64(afterList.Alloc)/1024.0)
	if listScrollKB > 2048 {
		t.Fatalf("guios2 5,000-row scroll allocated %.1f KB/frame, over 2048 KB budget", listScrollKB)
	}
	_ = strconv.Itoa(frames)
}
