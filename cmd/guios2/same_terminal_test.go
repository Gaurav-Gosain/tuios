//go:build linux || darwin

package main

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	tuiapp "github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/input"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

type cellBox struct{ x, y, w, h int }

func (a cellBox) near(b cellBox, by int) bool {
	off := func(p, q int) bool { return p-q > by || q-p > by }
	return !off(a.x, b.x) && !off(a.y, b.y) && !off(a.w, b.w) && !off(a.h, b.h)
}

type sameView struct {
	mode, focus, zoomed string
	panes               map[string]cellBox
	floats, minimized   []string
}

func (v sameView) String() string {
	names := make([]string, 0, len(v.panes))
	for n := range v.panes {
		names = append(names, n)
	}
	slices.Sort(names)
	var b strings.Builder
	fmt.Fprintf(&b, "%s focus=%s", v.mode, v.focus)
	if v.zoomed != "" {
		fmt.Fprintf(&b, " zoomed=%s", v.zoomed)
	}
	for _, n := range names {
		r := v.panes[n]
		fmt.Fprintf(&b, " %s@%d,%d:%dx%d", n, r.x, r.y, r.w, r.h)
	}
	if len(v.floats) > 0 {
		fmt.Fprintf(&b, " floats=%s", strings.Join(v.floats, "<"))
	}
	if len(v.minimized) > 0 {
		fmt.Fprintf(&b, " minimized=%s", strings.Join(v.minimized, ","))
	}
	return b.String()
}

func (v sameView) differs(o sameView, by int) string {
	switch {
	case v.mode != o.mode:
		return "the layout"
	case v.focus != o.focus:
		return "the focus"
	case v.zoomed != o.zoomed:
		return "the zoomed pane"
	case !slices.Equal(v.floats, o.floats):
		return "the stacking order"
	case !slices.Equal(v.minimized, o.minimized):
		return "the minimized panes"
	case v.zoomed != "":
		return ""
	case len(v.panes) != len(o.panes):
		return "the panes shown"
	}
	for n, r := range v.panes {
		if q, ok := o.panes[n]; !ok || !r.near(q, by) {
			return "the box of " + n
		}
	}
	return ""
}

type sameRig struct {
	*parityRig
	term  *tuiapp.OS
	tc    *session.TUIClient
	mu    sync.Mutex
	queue []func()
	names map[string]string
	count [2]int
	steps []string
	slack int

	before sameView
}

const (
	sameTerm  = "Terminal"
	sameGuios = "Guios"
)

func sameSetup(t *testing.T, panes int) *sameRig {
	t.Helper()
	motion := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = motion })
	tuiapp.SetInputHandler(input.HandleInput)
	p := paritySetup(t)
	r := &sameRig{parityRig: p, names: map[string]string{}, slack: 2}
	for _, name := range []string{sameTerm, sameGuios} {
		if _, err := p.vc.Call("new-session", map[string]any{"name": name, "cwd": p.home}); err != nil {
			t.Fatal(err)
		}
		for range panes - 1 {
			newDaemonWindow(t, p.vc, name, "", p.home, "exec cat", 1)
		}
	}
	p.mount(true)
	p.tt.SetReduceMotion(true)
	p.selectName(sameGuios, panes)
	cols, rows := p.st.Grid()
	if cols < 40 || rows < 12 {
		t.Fatalf("guios reports a pane area of %dx%d cells", cols, rows)
	}
	r.attach(cols, rows)
	r.settle()
	r.command("mode bsp", func() { r.setTermMode("bsp") }, func() { r.guiosMode("bsp") })
	return r
}

func (r *sameRig) attach(cols, rows int) {
	t := r.t
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Startup.Tiled = false
	probe := tuiapp.NewOS(tuiapp.OSOptions{UserConfig: cfg, Width: cols, Height: rows})
	probe.Width, probe.Height, probe.EffectiveWidth, probe.EffectiveHeight = cols, rows, cols, rows
	w, h := cols+cols-probe.PaneWidth(), rows+rows-probe.PaneHeight()
	probe.Cleanup()

	c := session.NewTUIClient()
	if err := c.Connect("test", w, h); err != nil {
		t.Fatal(err)
	}
	state, err := c.AttachSession(sameTerm, false, w, h)
	if err != nil {
		t.Fatal(err)
	}
	c.StartReadLoop()
	t.Cleanup(func() { _ = c.Close() })
	m := tuiapp.NewOS(tuiapp.OSOptions{UserConfig: cfg, IsDaemonSession: true, DaemonClient: c, SessionName: c.SessionName(), Width: w, Height: h})
	t.Cleanup(m.Cleanup)
	if m.KeybindRegistry == nil {
		m.KeybindRegistry = config.NewKeybindRegistry(cfg)
	}
	m.Width, m.Height, m.EffectiveWidth, m.EffectiveHeight = w, h, w, h
	m.Settings.Motion = config.MotionNone
	r.term, r.tc = m, c
	c.OnStateSync(func(s *session.SessionState, _, source string) {
		r.post(func() {
			if err := m.ApplyStateSyncFrom(s, source); err != nil {
				t.Errorf("apply a state sync: %v", err)
			}
		})
	})
	c.OnSessionResize(func(width, height, clients int, reserve session.LayoutReserve) {
		gen := c.SessionLayoutGeneration()
		r.post(func() {
			r.update(tuiapp.SessionResizeMsg{Width: width, Height: height, ClientCount: clients, Reserve: reserve, Generation: gen})
		})
	})
	for _, fn := range []func() error{func() error { return m.RestoreFromState(state) }, m.RestoreTerminalStates, m.SetupPTYOutputHandlers} {
		if err := fn(); err != nil {
			t.Fatal(err)
		}
	}
	m.SyncDaemonPTYDimensions()
	for _, w := range m.Windows {
		w.EnableCallbacks()
	}
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-m.WindowExitChan:
			}
		}
	}()
	if m.PaneWidth() != cols || m.PaneHeight() != rows {
		t.Fatalf("the terminal lays out %dx%d cells and guios %dx%d", m.PaneWidth(), m.PaneHeight(), cols, rows)
	}
}

func (r *sameRig) post(f func()) {
	r.mu.Lock()
	r.queue = append(r.queue, f)
	r.mu.Unlock()
}

func (r *sameRig) take() func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.queue) == 0 {
		return nil
	}
	f := r.queue[0]
	r.queue = r.queue[1:]
	return f
}

func (r *sameRig) update(msg tea.Msg) {
	_, cmd := r.term.Update(msg)
	r.exec(cmd)
}

func (r *sameRig) exec(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		if msg == nil {
			return
		}
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeFor[tea.Cmd]() {
			for i := range v.Len() {
				if c, ok := v.Index(i).Interface().(tea.Cmd); ok {
					r.post(func() { r.exec(c) })
				}
			}
			return
		}
		r.post(func() { r.update(msg) })
	}()
}

func (r *sameRig) pump(d time.Duration) {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		for f := r.take(); f != nil && time.Now().Before(end); f = r.take() {
			f()
		}
		r.tt.Frame()
		time.Sleep(4 * time.Millisecond)
	}
}

func (r *sameRig) settle() {
	was, since := "", time.Now()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
		r.pump(30 * time.Millisecond)
		now := r.terminalView().String() + r.guiosView().String()
		if now != was {
			was, since = now, time.Now()
		} else if time.Since(since) > 150*time.Millisecond {
			return
		}
	}
}

func (r *sameRig) name(side int, id string) string {
	if n := r.names[id]; n != "" {
		return n
	}
	n := string(rune('A' + r.count[side]))
	r.count[side]++
	r.names[id] = n
	return n
}

func (r *sameRig) terminalView() sameView {
	m := r.term
	m.CompleteAllAnimations()
	v := sameView{mode: "floating", panes: map[string]cellBox{}}
	if m.AutoTiling {
		v.mode = map[bool]string{true: "scrolling", false: map[bool]string{true: "bsp", false: "master-stack"}[m.UseBSPLayout]}[m.UseScrollingLayout]
	}
	for _, w := range m.Windows {
		if !w.IsScratch {
			r.name(0, w.ID)
		}
	}
	if fw := m.GetFocusedWindow(); fw != nil {
		v.focus = r.name(0, fw.ID)
	}
	var floats, mins []*terminal.Window
	for _, w := range m.Windows {
		if w.Workspace != m.CurrentWorkspace || w.IsScratch {
			continue
		}
		n := r.name(0, w.ID)
		if w.Minimized {
			mins = append(mins, w)
			continue
		}
		if w.Zoomed {
			v.zoomed = n
		}
		v.panes[n] = cellBox{w.X - m.PaneLeft(), w.Y - m.PaneTop(), w.Width, w.Height}
		if !m.AutoTiling || w.IsFloating {
			floats = append(floats, w)
		}
	}
	slices.SortStableFunc(floats, func(a, b *terminal.Window) int { return a.Z - b.Z })
	slices.SortStableFunc(mins, func(a, b *terminal.Window) int { return cmp.Compare(a.MinimizedAt, b.MinimizedAt) })
	for _, w := range floats {
		v.floats = append(v.floats, r.name(0, w.ID))
	}
	for _, w := range mins {
		v.minimized = append(v.minimized, r.name(0, w.ID))
	}
	return v
}

func (r *sameRig) guiosView() sameView {
	s := r.current()
	v := sameView{panes: map[string]cellBox{}}
	if s == nil {
		return v
	}
	d := r.data()
	v.mode, v.zoomed = d.LayoutMode, ""
	for _, id := range s.Panes.Peek() {
		r.name(1, id)
	}
	if f := s.Focus.Peek(); f != "" {
		v.focus = r.name(1, f)
	}
	if z := s.Zoomed.Peek(); z != "" {
		v.zoomed = r.name(1, z)
	}
	cols, rows := r.st.Grid()
	area := r.stageArea()
	for _, id := range s.Panes.Peek() {
		box, ok := r.paneBox(id)
		if !ok {
			continue
		}
		cw, ch := area.W/float32(cols), area.H/float32(rows)
		g := float32(theme.PaneGap) / 2
		at := func(px, unit float32) int { return int(math.Round(float64(px / unit))) }
		x, y := at(box.X-g-area.X, cw), at(box.Y-g-area.Y, ch)
		v.panes[r.name(1, id)] = cellBox{x, y, at(box.X+box.W+g-area.X, cw) - x, at(box.Y+box.H+g-area.Y, ch) - y}
	}
	if a := s.Arrange.Peek(); a != nil {
		for _, id := range a.Float {
			v.floats = append(v.floats, r.name(1, id))
		}
	}
	for _, p := range d.Minimized {
		v.minimized = append(v.minimized, r.name(1, p.ID))
	}
	return v
}

func (r *sameRig) stageArea() ui.Rect {
	size := r.uiCtx.Size().Peek()
	left := theme.SidebarWidthFor(size.Width)
	g := float32(theme.PaneGap) / 2
	return ui.Rect{X: left + theme.PaneOuter - g, Y: theme.TopBar - g, W: size.Width - left - 2*theme.PaneOuter + 2*g, H: size.Height - theme.TopBar - theme.PaneOuter + 2*g}
}

func (r *sameRig) paneBox(id string) (ui.Rect, bool) {
	p := r.st.Pane(id)
	if p == nil {
		return ui.Rect{}, false
	}
	area := r.stageArea()
	var best ui.Rect
	for _, n := range r.tt.AccessAll() {
		b := n.UnclippedBounds
		if n.Name == p.Title.Peek() && b.Y >= area.Y && b.W*b.H > best.W*best.H {
			best = b
		}
	}
	return best, best.W > 40 && best.H > 40
}

func (r *sameRig) title() {
	for side, name := range []string{sameTerm, sameGuios} {
		for id, n := range r.names {
			owner := 0
			if r.st.Pane(id) != nil && r.st.Pane(id).Session == r.current().ID {
				owner = 1
			}
			if owner == side {
				_, _ = r.vc.Call("set-window", map[string]any{"session": name, "window": id, "name": "pane " + n})
			}
		}
	}
}

func (r *sameRig) command(name string, terminal, guios func()) {
	r.t.Helper()
	r.steps = append(r.steps, name)
	terminal()
	guios()
	r.settle()
	r.title()
	r.settle()
	r.compare()
}

func (r *sameRig) compare() {
	r.t.Helper()
	a, b := r.terminalView(), r.guiosView()
	if what := a.differs(b, r.slack); what != "" {
		r.t.Fatalf("after %s: %s differs\n  before   %s\n  terminal %s\n  guios    %s", strings.Join(r.steps, ", "), what, r.before, a, b)
	}
	r.before = a
}

func (r *sameRig) do(id string) {
	r.t.Helper()
	r.command(id, func() {
		id := id
		if dir, ok := strings.CutPrefix(id, "pane."); ok {
			id = "terminal_focus_" + dir
		}
		handled, cmd := input.RunActionByName(id, r.term)
		if !handled {
			r.t.Fatalf("the terminal has no action %s", id)
		}
		if r.term.SidebarFocused {
			r.term.ExitSidebarFocus()
		}
		if !r.term.TakeIntentSent() {
			r.term.SyncStateToDaemon()
		}
		r.exec(cmd)
	}, func() {
		r.tt.Frame()
		e := actions.Entry{ID: id}
		if !r.ch.reg.Runs(e) {
			r.t.Fatalf("guios has no action %s", id)
		}
		r.ch.reg.Run(e)
	})
}

func (r *sameRig) termPane(name string) (x, y int) {
	r.t.Helper()
	m := r.term
	for _, w := range m.Windows {
		if r.name(0, w.ID) != name {
			continue
		}
		left, right := max(w.X, m.PaneLeft()), min(w.X+w.Width, m.PaneLeft()+m.PaneWidth())
		if right-left < 3 {
			break
		}
		return (left + right) / 2, w.Y + w.Height/2
	}
	r.t.Fatalf("after %s: the terminal does not show %s", strings.Join(r.steps, ", "), name)
	return 0, 0
}

func (r *sameRig) guiosPane(name string) (ui.Rect, string) {
	r.t.Helper()
	area := r.stageArea()
	for _, id := range r.current().Panes.Peek() {
		if r.name(1, id) != name {
			continue
		}
		if b, ok := r.paneBox(id); ok {
			x, right := max(b.X, area.X), min(b.X+b.W, area.X+area.W)
			if right-x > 8 {
				b.X, b.W = x, right-x
				return b, id
			}
		}
	}
	r.t.Fatalf("after %s: guios does not show %s", strings.Join(r.steps, ", "), name)
	return ui.Rect{}, ""
}

func (r *sameRig) click(name string) {
	r.t.Helper()
	r.command("click "+name, func() {
		x, y := r.termPane(name)
		r.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		r.update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		r.term.SyncStateToDaemon()
	}, func() {
		b, _ := r.guiosPane(name)
		r.tt.ClickAt(b.Center())
	})
}

func (r *sameRig) wheel(name string, notches int) {
	r.t.Helper()
	r.command(fmt.Sprintf("wheel %d", notches), func() {
		x, y := r.termPane(name)
		button := tea.MouseWheelDown
		if notches < 0 {
			button = tea.MouseWheelUp
		}
		for range max(notches, -notches) {
			r.update(tea.MouseWheelMsg{X: x, Y: y, Button: button, Mod: tea.ModShift})
		}
		r.term.SyncStateToDaemon()
	}, func() {
		b, _ := r.guiosPane(name)
		step := float32(1)
		if notches < 0 {
			step = -1
		}
		for range max(notches, -notches) {
			r.tt.Wheel(b.Center(), 0, step, false, ui.Shift)
		}
	})
}

func (r *sameRig) dragColumn(name, onto string, action string) {
	r.t.Helper()
	r.command("drag "+name+" past "+onto, func() {
		_, cmd := input.RunActionByName(action, r.term)
		if !r.term.TakeIntentSent() {
			r.term.SyncStateToDaemon()
		}
		r.exec(cmd)
	}, func() {
		from, _ := r.guiosPane(name)
		to, _ := r.guiosPane(onto)
		by := from.W * 0.7
		if to.X < from.X {
			by = -by
		}
		r.tt.Drag(ui.Point{X: from.X + 60, Y: from.Y + 12}, ui.Point{X: from.X + 60 + by, Y: from.Y + 60})
	})
}

func (r *sameRig) setTermMode(mode string) {
	map[string]func(){
		"bsp": r.term.EnableBSPLayout, "scrolling": r.term.EnableScrollingLayout,
		"master-stack": r.term.EnableMasterStackLayout, "floating": r.term.DisableAllTiling,
	}[mode]()
	r.term.SyncStateToDaemon()
}

func (r *sameRig) guiosMode(mode string) {
	id := map[string]string{"bsp": "layout.bsp", "scrolling": "layout.scrolling", "master-stack": "layout.master", "floating": "layout.floating"}[mode]
	r.ch.reg.Run(actions.Entry{ID: id})
}

func (r *sameRig) mode(mode string) {
	r.t.Helper()
	r.command("mode "+mode, func() { r.setTermMode(mode) }, func() { r.guiosMode(mode) })
}

func (r *sameRig) wander(seed uint64, n int, ids []string) {
	r.t.Helper()
	rnd := rand.New(rand.NewPCG(seed, 7))
	for range n {
		id := ids[rnd.IntN(len(ids))]
		shown := len(r.guiosView().panes)
		if id == "new_window" && shown >= 7 || strings.HasPrefix(id, "close") && shown <= 2 || id == "minimize_window" && shown <= 2 {
			continue
		}
		r.do(id)
	}
}

func TestSameScrollingWalks(t *testing.T) {
	for seed := range uint64(sameWalks()) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			r := sameSetup(t, 3)
			r.mode("scrolling")
			r.wander(seed+1, 24, []string{"terminal_focus_left", "terminal_focus_right", "terminal_focus_left", "terminal_focus_right", "pane.up", "pane.down", "new_window", "new_window", "close_window",
				"scroll_move_left", "scroll_move_right", "scroll_cycle_width", "scroll_maximize", "scroll_consume", "scroll_expel", "next_window", "prev_window", "swap_left", "swap_right", "swap_up", "toggle_zoom",
				"minimize_window", "restore_all", "terminal_next_window", "terminal_prev_window"})
		})
	}
}

func sameWalks() int {
	if n, err := strconv.Atoi(os.Getenv("GUIOS_SAME_WALKS")); err == nil && n > 0 {
		return n
	}
	return 2
}

// TestSameScrolling runs fixed steps of the scrolling layout in both apps.
// One thing is not compared: a zoomed pane fills the stage in guios, while the
// terminal leaves its neighbours at the edges, because the title bar and the
// sidebar of a window already say that the pane is zoomed.
func TestSameScrolling(t *testing.T) {
	r := sameSetup(t, 3)
	r.mode("scrolling")
	for _, id := range []string{"terminal_focus_left", "terminal_focus_left", "new_window", "terminal_focus_right", "terminal_focus_right", "terminal_focus_right",
		"scroll_move_left", "new_window", "scroll_cycle_width", "scroll_cycle_width", "terminal_focus_left", "scroll_maximize", "scroll_consume", "pane.up", "pane.down",
		"scroll_expel", "next_window", "next_window", "prev_window", "close_window", "swap_left", "swap_right", "scroll_move_right", "toggle_zoom", "toggle_zoom", "close_window"} {
		r.do(id)
	}
}

// TestSameScrollingPointer works the strip with the pointer in both apps. A
// column dragged by its title goes where scroll_move_left and
// scroll_move_right put it: in the terminal such a drag swaps two panes, and
// guios shows the place between two columns instead.
func TestSameScrollingPointer(t *testing.T) {
	r := sameSetup(t, 3)
	r.mode("scrolling")
	r.do("new_window")
	r.do("terminal_focus_left")
	r.do("terminal_focus_left")
	r.wheel("B", 2)
	r.wheel("B", -1)
	r.click("C")
	r.click("C")
	r.wheel("C", 9)
	r.wheel("D", -9)
	r.click("A")
	r.do("terminal_focus_right")
	r.do("scroll_cycle_width")
	r.do("scroll_cycle_width")
	r.do("scroll_cycle_width")
	r.do("scroll_cycle_width")
	r.dragColumn("B", "C", "scroll_move_right")
	r.dragColumn("B", "C", "scroll_move_left")
}

// TestStripFeel holds how the strip moves under the hand: it follows a
// touchpad one to one also over a pane, keeps going after the lift, stops at
// its ends, glides on a focus change, and a drag of a column's edge widens it
// at once.
func TestStripFeel(t *testing.T) {
	r := sameSetup(t, 3)
	r.mode("scrolling")
	r.do("new_window")
	r.tt.SetReduceMotion(false)
	x := func(name string) float32 {
		for _, id := range r.current().Panes.Peek() {
			if r.name(1, id) == name {
				b, _ := r.paneBox(id)
				return b.X
			}
		}
		return 0
	}
	area := r.stageArea()
	mid := area.Center()
	first := x("A")
	if first >= area.X {
		t.Fatalf("the strip starts at %v, not scrolled to the new column", first)
	}
	r.tt.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollBegan})
	for i := range 6 {
		r.tt.SendScroll(mid, ui.ScrollEvent{DX: -30, DY: 4, Precise: true, Phase: ui.ScrollMoved})
		if got, want := x("A"), first+float32(i+1)*30; abs(got-want) > 1 {
			t.Fatalf("after %d moves of 30 the strip is at %v, want %v", i+1, got, want)
		}
	}
	r.tt.SendScroll(mid, ui.ScrollEvent{Precise: true, Phase: ui.ScrollEnded})
	lifted := x("A")
	r.pump(80 * time.Millisecond)
	if runtime.GOOS != "darwin" && x("A") <= lifted+8 {
		t.Errorf("the strip stopped at the lift: %v, then %v", lifted, x("A"))
	}
	r.settle()
	for range 40 {
		r.tt.SendScroll(mid, ui.ScrollEvent{DX: -200, Precise: true, Phase: ui.ScrollMoved})
	}
	if got := x("A"); abs(got-area.X-float32(theme.PaneGap)/2) > 1 {
		t.Errorf("the strip scrolled past its start: %v, the stage starts at %v", got, area.X)
	}
	r.settle()
	r.do("next_window")
	r.settle()
	was := x("A")
	r.ch.reg.Run(actions.Entry{ID: "prev_window"})
	seen := map[int]bool{}
	for range 60 {
		r.pump(5 * time.Millisecond)
		seen[int(x("A"))] = true
	}
	if len(seen) < 5 {
		t.Errorf("the focus change jumped: from %v over %v", was, seen)
	}
	r.settle()
	r.ch.reg.Run(actions.Entry{ID: "next_window"})
	r.settle()
	b, _ := r.guiosPane("A")
	edge := ui.Point{X: b.X + b.W + 2, Y: b.Center().Y}
	r.tt.Press(edge, 0)
	r.tt.MoveTo(ui.Point{X: edge.X - 60, Y: edge.Y})
	r.tt.Frame()
	if now, _ := r.guiosPane("A"); abs(now.W-b.W+60) > 1 {
		t.Errorf("a drag of the edge by 60 made the column %v wide, from %v", now.W, b.W)
	}
	r.tt.Release(ui.Point{X: edge.X - 60, Y: edge.Y})
	r.settle()
	if now, _ := r.guiosPane("A"); abs(now.W-b.W+60) > 9 {
		t.Errorf("the column is %v wide after the drag, from %v", now.W, b.W)
	}
	b, _ = r.guiosPane("A")
	at := ui.Point{X: b.X + 60, Y: b.Y + 12}
	r.tt.Press(at, 0)
	for i := range 20 {
		r.tt.MoveTo(ui.Point{X: at.X + float32(i+1)*b.W/20, Y: at.Y})
	}
	r.pump(80 * time.Millisecond)
	if x("B") > area.X+40 {
		t.Errorf("column B did not make room for A: it is at %v", x("B"))
	}
	r.tt.Release(ui.Point{X: at.X + b.W, Y: at.Y})
	path := [][2]float32{{x("A"), x("B")}}
	for range 80 {
		r.pump(5 * time.Millisecond)
		path = append(path, [2]float32{x("A"), x("B")})
	}
	for i, p := range path[1:] {
		if abs(p[0]-path[i][0]) > b.W/3 || abs(p[1]-path[i][1]) > b.W/3 {
			t.Errorf("the drop jumped from %v to %v", path[i], p)
		}
	}
	if x("A") < x("B") {
		t.Errorf("column A did not move past B: %v and %v", x("A"), x("B"))
	}
}

func abs(v float32) float32 { return max(v, -v) }
