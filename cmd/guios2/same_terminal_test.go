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
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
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
	pip                 string
	scratch             string
	box                 cellBox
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
	if v.pip != "" {
		fmt.Fprintf(&b, " pip=%s", v.pip)
	}
	if v.scratch != "" {
		fmt.Fprintf(&b, " scratch=%s@%d,%d:%dx%d", v.scratch, v.box.x, v.box.y, v.box.w, v.box.h)
	}
	return b.String()
}

func (v sameView) differs(o sameView, by int) string {
	switch {
	case v.scratch != o.scratch:
		return "the scratch box"
	case !v.box.near(o.box, by):
		return "the size of the scratch box"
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
	case v.pip != o.pip:
		return "the picture in picture"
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
	return sameSetupWith(t, panes, nil)
}

func sameSetupWith(t *testing.T, panes int, edit func(*config.UserConfig)) *sameRig {
	t.Helper()
	motion := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = motion })
	tuiapp.SetInputHandler(input.HandleInput)
	p := paritySetup(t)
	p.config = edit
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
	cfg := r.userConfig()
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
			r.update(tuiapp.StateSyncMsg{State: s, SourceID: source, Attach: c.AttachGeneration()})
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
		if !w.IsScratch || w.Workspace == m.CurrentWorkspace {
			r.name(0, w.ID)
		}
	}
	if box, ok := m.ScratchBox(); ok {
		v.scratch = m.ScratchTitle()
		v.box = cellBox{box.X - m.GetLeftMargin(), box.Y - m.GetTopMargin(), box.W, box.H}
	}
	if fw := m.GetFocusedWindow(); fw != nil {
		v.focus = r.name(0, fw.ID)
	}
	var floats, mins []*terminal.Window
	for _, w := range m.Windows {
		if w.Workspace != m.CurrentWorkspace {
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
	if id := m.PiPWindowID(); id != "" {
		m.View()
		w, h := m.ViewContentWidth(), m.ViewUsableHeight()
		for i, at := range [][2]int{{w - 3, h - 3}, {2, h - 3}, {w - 3, 2}, {2, 2}} {
			if m.PiPAt(m.GetLeftMargin()+at[0], m.GetTopMargin()+at[1]) {
				v.pip = r.name(0, id) + " " + pipPlaces[i]
			}
		}
	}
	return v
}

func (r *sameRig) guiosView() sameView {
	s := r.st.Active()
	v := sameView{panes: map[string]cellBox{}}
	if s == nil {
		return v
	}
	d := s.Data.Peek()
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
	if b, name, ok := r.scratchBox(); ok {
		g := float32(theme.PaneGap) / 2
		cw, ch := area.W/float32(cols), area.H/float32(rows)
		at := func(px, unit float32) int { return int(math.Round(float64(px / unit))) }
		v.scratch, v.box = name, cellBox{at(b.X-g-area.X, cw), at(b.Y-g-area.Y, ch), at(b.W+2*g, cw), at(b.H+2*g, ch)}
		cols, rows = v.box.w-2, v.box.h-2
		area = r.innerArea(b)
	}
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
	r.uncrowd(&v, s, area, cols, rows)
	if a := s.Arrange.Peek(); a != nil {
		for _, id := range a.Float {
			v.floats = append(v.floats, r.name(1, id))
		}
	}
	for _, p := range d.Minimized {
		v.minimized = append(v.minimized, r.name(1, p.ID))
	}
	if id := r.sh.PinnedPane(); id != "" {
		if b, ok := r.pinned(); ok {
			i := 0
			if b.X+b.W/2 < area.X+area.W/2 {
				i++
			}
			if b.Y+b.H/2 < area.Y+area.H/2 {
				i += 2
			}
			v.pip = r.name(1, id) + " " + pipPlaces[i]
		}
	}
	return v
}

var pipPlaces = []string{"bottom right", "bottom left", "top right", "top left"}

func (r *sameRig) pinned() (ui.Rect, bool) {
	for _, n := range r.tt.AccessAll() {
		if n.Name == "Go to the pinned pane" && n.Bounds.W > 0 {
			return n.Bounds, true
		}
	}
	return ui.Rect{}, false
}

func (r *sameRig) scratchBox() (ui.Rect, string, bool) {
	for _, n := range r.tt.AccessAll() {
		if name, ok := strings.CutPrefix(n.Name, "Scratch terminal "); ok && n.Bounds.W > 0 {
			return n.Bounds, name, true
		}
	}
	return ui.Rect{}, "", false
}

func (r *sameRig) innerArea(b ui.Rect) ui.Rect {
	const edge = 1.5
	g := float32(theme.PaneGap) / 2
	return ui.Rect{X: b.X + edge + theme.PaneOuter - g, Y: b.Y + edge + slot.PinnedHeight - g,
		W: b.W - 2*edge - 2*theme.PaneOuter + 2*g, H: b.H - 2*edge - slot.PinnedHeight - theme.PaneOuter + 2*g}
}

func (r *sameRig) uncrowd(v *sameView, s *store.Session, area ui.Rect, cols, rows int) {
	in := layout.Input{Tree: s.Layout.Peek(), Panes: s.Panes.Peek(), Focus: s.Focus.Peek(), Zoomed: s.Zoomed.Peek(), Arrange: s.Arrange.Peek(), W: area.W, H: area.H, Gap: theme.PaneGap}
	if base := layout.Compute(in); layout.Fit(in, base, 19).Equal(base) {
		return
	}
	in.W, in.H, in.Gap = float32(cols), float32(rows), 0
	base := layout.Compute(in)
	for _, id := range base.Order {
		b := base.Rects[id]
		at := func(f float32) int { return int(math.Round(float64(f))) }
		v.panes[r.name(1, id)] = cellBox{at(b.X), at(b.Y), at(b.X+b.W) - at(b.X), at(b.Y+b.H) - at(b.Y)}
	}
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
			if r.st.Pane(id) != nil && r.st.Under(r.st.Pane(id).Session) == r.current() {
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

func (r *sameRig) asked() string {
	a := r.current().Arrange.Peek()
	if a == nil {
		return "no arrangement"
	}
	v := sameView{panes: map[string]cellBox{}}
	for id, b := range a.Rects {
		v.panes[r.name(1, id)] = cellBox{b.X, b.Y, b.W, b.H}
	}
	return v.String()
}

func (r *sameRig) compare() {
	r.t.Helper()
	a, b := r.terminalView(), r.guiosView()
	if what := a.differs(b, r.slack); what != "" {
		r.t.Fatalf("after %s: %s differs\n  before   %s\n  terminal %s\n  guios    %s\n  asked    %s", strings.Join(r.steps, ", "), what, r.before, a, b, r.asked())
	}
	for _, id := range r.st.Active().Panes.Peek() {
		if p := r.panes.Pane(id); p.State.Peek() == term.Failed {
			r.t.Fatalf("after %s: guios cannot open pane %s: %s", strings.Join(r.steps, ", "), r.name(1, id), p.Err.Peek())
		}
	}
	r.before = a
	if os.Getenv("GUIOS_SAME_LOG") != "" {
		r.t.Logf("%s\n  terminal %s\n  guios    %s", r.steps[len(r.steps)-1], a, b)
	}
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
		if r.ch.reg.Runs(e) {
			r.ch.reg.Run(e)
			return
		}
		r.trigger(id, "bind "+id)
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
	for _, id := range r.st.Active().Panes.Peek() {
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

func (r *sameRig) dragCells(what string, name string, grab func(cellBox) (x, y int), dx, dy int, button tea.MouseButton) {
	r.t.Helper()
	box := r.terminalView().panes[name]
	gx, gy := grab(box)
	r.command(fmt.Sprintf("%s %s by %d,%d", what, name, dx, dy), func() {
		x, y := r.term.PaneLeft()+gx, r.term.PaneTop()+gy
		r.update(tea.MouseClickMsg{X: x, Y: y, Button: button})
		for i := 1; i <= 4; i++ {
			r.update(tea.MouseMotionMsg{X: x + dx*i/4, Y: y + dy*i/4, Button: button})
		}
		r.update(tea.MouseReleaseMsg{X: x + dx, Y: y + dy, Button: button})
		r.term.SyncStateToDaemon()
	}, func() {
		area := r.stageArea()
		cols, rows := r.st.Grid()
		cw, ch := area.W/float32(cols), area.H/float32(rows)
		at := ui.Point{X: area.X + (float32(gx)+0.5)*cw, Y: area.Y + (float32(gy)+0.6)*ch}
		if button == tea.MouseRight {
			b, _ := r.guiosPane(name)
			at.X, at.Y = b.X, b.Y
			if gx > box.x+box.w/2 {
				at.X = b.X + b.W
			}
			if gy > box.y+box.h/2 {
				at.Y = b.Y + b.H
			}
		}
		r.tt.Press(at, 0)
		for i := 1; i <= 4; i++ {
			r.tt.MoveTo(ui.Point{X: at.X + float32(dx*i)*cw/4, Y: at.Y + float32(dy*i)*ch/4})
			r.tt.Frame()
		}
		r.tt.Release(ui.Point{X: at.X + float32(dx)*cw, Y: at.Y + float32(dy)*ch})
	})
}

func (r *sameRig) drag(name string, dx, dy int) {
	r.t.Helper()
	r.dragCells("drag", name, func(b cellBox) (int, int) { return b.x + min(b.w/2, 24), b.y }, dx, dy, tea.MouseLeft)
}

func (r *sameRig) dragTo(name string, x, y int) {
	r.t.Helper()
	b := r.terminalView().panes[name]
	r.drag(name, x-b.x-min(b.w/2, 24), y-b.y)
}

func (r *sameRig) size(name, corner string, dx, dy int) {
	r.t.Helper()
	r.dragCells("size "+corner, name, func(b cellBox) (int, int) {
		x, y := b.x, b.y
		if strings.Contains(corner, "right") {
			x = b.x + b.w - 1
		}
		if strings.Contains(corner, "bottom") {
			y = b.y + b.h - 1
		}
		return x, y
	}, dx, dy, tea.MouseRight)
}

// TestSameFloatingPointer works floating panes with the pointer in both apps:
// it drags them by the title, sizes them at the corners, drops them at the
// edges of the area and past them. The terminal opens a new pane at the
// pointer when it has seen one. guios opens it in the middle, because the
// pointer is often on a menu or on the sidebar then, so the test takes the
// pointer of the terminal away.
func TestSameFloatingPointer(t *testing.T) {
	r := sameSetup(t, 3)
	r.do("window_prefix_float")
	r.drag("C", -20, 0)
	r.size("C", "bottom right", 8, -4)
	r.size("C", "top left", -6, 3)
	r.size("C", "top right", 5, -2)
	r.size("C", "bottom left", 4, 2)
	r.size("C", "bottom right", -60, -30)
	r.drag("C", -90, 4)
	r.drag("C", 30, 60)
	r.drag("C", 10, -20)
	r.dragTo("C", 1, 18)
	r.do("terminal_focus_right")
	r.mode("floating")
	r.update(tea.MouseMotionMsg{})
	r.do("new_window")
	r.drag("D", 6, 3)
	r.click("C")
	r.dragTo("D", 60, 10)
	r.dragTo("D", 0, 18)
	r.dragTo("D", 104, 18)
	r.dragTo("D", 50, 0)
	r.do("unsnap")
	r.dragTo("D", 1, 1)
	r.dragTo("D", 103, 1)
	r.dragTo("D", 1, 35)
	r.dragTo("D", 103, 35)
	r.do("toggle_tiling")
}

func (r *sameRig) resize(w, h float32) {
	r.t.Helper()
	r.steps = append(r.steps, fmt.Sprintf("resize %vx%v", w, h))
	cols, rows := r.st.Grid()
	side, top := r.term.Width-cols, r.term.Height-rows
	r.update(tea.WindowSizeMsg{Width: r.term.Width, Height: r.term.Height})
	r.tt.Resize(w, h)
	r.pump(150 * time.Millisecond)
	r.settle()
	cols, rows = r.st.Grid()
	r.update(tea.WindowSizeMsg{Width: cols + side, Height: rows + top})
	r.settle()
	r.compare()
}

// TestSameFloatingResize makes the window smaller and larger with panes that
// float near its far corner. Both apps keep them in reach.
func TestSameFloatingResize(t *testing.T) {
	for _, mode := range []string{"bsp", "floating"} {
		t.Run(mode, func(t *testing.T) {
			r := sameSetup(t, 3)
			r.mode(mode)
			if mode == "bsp" {
				r.do("window_prefix_float")
			}
			r.do("snap_corner_4")
			r.drag("C", 18, 8)
			r.resize(900, 560)
			r.do("terminal_focus_left")
		})
	}
}

// TestSameTiledDrops drops a tiled pane on the middle and the sides of
// another in both apps.
func TestSameTiledDrops(t *testing.T) {
	r := sameSetup(t, 3)
	on := func(name, target string, fx, fy float32) {
		b := r.terminalView().panes[target]
		r.dragTo(name, b.x+int(float32(b.w)*fx), b.y+int(float32(b.h)*fy))
	}
	on("A", "B", 0.5, 0.5)
	on("A", "C", 0.1, 0.5)
	on("B", "C", 0.5, 0.92)
	on("C", "A", 0.94, 0.5)
	on("A", "B", 0.5, 0.05)
	on("A", "B", 0.5, 0.05)
	r.mode("master-stack")
	on("A", "C", 0.1, 0.5)
}

// TestSameFloating runs fixed steps with one pane that floats over a tiled
// layout, and then with tiling off.
func TestFloatingSign(t *testing.T) {
	p := paritySetup(t)
	p.session("Atlas", 2)
	p.mount(false)
	p.selectName("Atlas", 2)
	p.focus(p.current().Panes.Peek()[0])
	signs := func() (n int) {
		for _, a := range p.tt.AccessAll() {
			if a.Name == "Floating" {
				n++
			}
		}
		return n
	}
	p.layoutMode("bsp")
	p.wait("no sign on a tiled pane", func() bool { return signs() == 0 })
	p.trigger("window_prefix_float", "")
	p.wait("one sign on the floating pane", func() bool { return signs() == 1 })
	p.layoutMode("floating")
	p.wait("no sign with tiling off", func() bool { return signs() == 0 })
}

func TestSameFloating(t *testing.T) {
	r := sameSetup(t, 3)
	for _, id := range []string{"terminal_focus_left", "window_prefix_float", "snap_left", "snap_corner_2", "unsnap", "terminal_focus_right", "next_window", "window_prefix_float", "window_prefix_float",
		"toggle_tiling", "new_window", "new_window", "snap_right", "snap_corner_3", "next_window", "snap_fullscreen", "unsnap", "swap_left", "minimize_window", "new_window", "restore_all", "close_window",
		"toggle_zoom", "toggle_zoom", "toggle_tiling"} {
		r.do(id)
	}
}

// TestSameFloatingWalks runs generated steps with floating panes in both
// apps, over each tiled layout and with tiling off.
func TestSameFloatingWalks(t *testing.T) {
	for seed := range uint64(sameWalks()) {
		for _, mode := range []string{"bsp", "floating", "scrolling", "master-stack"} {
			t.Run(mode+"/"+strconv.FormatUint(seed, 10), func(t *testing.T) {
				r := sameSetup(t, 3)
				if mode != "bsp" {
					r.mode(mode)
				}
				r.wander(seed+1, 20, []string{"terminal_focus_left", "terminal_focus_right", "pane.up", "pane.down", "new_window", "new_window", "close_window", "next_window", "prev_window",
					"window_prefix_float", "window_prefix_float", "window_prefix_float", "snap_left", "snap_right", "snap_corner_1", "snap_corner_4", "snap_fullscreen", "unsnap",
					"minimize_window", "restore_all", "swap_left", "swap_right", "toggle_zoom", "toggle_tiling"})
			})
		}
	}
}

// TestSamePictureInPicture pins a pane in both apps and follows it through
// focus changes, workspaces, minimize, a click on it and its close.
func TestSamePictureInPicture(t *testing.T) {
	r := sameSetup(t, 3)
	want := func(pip string) {
		t.Helper()
		if got := r.guiosView().pip; got != pip {
			t.Fatalf("after %s: the picture in picture is %q, want %q", strings.Join(r.steps, ", "), got, pip)
		}
	}
	jump := func() {
		t.Helper()
		r.command("click the view", func() { r.term.JumpToPiP(); r.term.SyncStateToDaemon() }, func() {
			b, ok := r.pinned()
			if !ok {
				t.Fatal("no pinned view")
			}
			r.tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		})
	}
	r.do("toggle_pip")
	want("")
	r.do("prev_window")
	want("C bottom right")
	jump()
	want("")
	r.do("minimize_window")
	want("C bottom right")
	r.do("switch_workspace_2")
	want("C bottom right")
	r.do("new_window")
	want("C bottom right")
	r.do("switch_workspace_1")
	jump()
	want("")
	r.do("switch_workspace_2")
	jump()
	want("")
	r.do("prev_window")
	r.do("toggle_pip")
	want("")
	r.do("toggle_pip")
	r.do("next_window")
	r.do("prev_window")
	r.do("close_window")
	want("")
	r.do("next_window")
	want("")
}

func (r *sameRig) focusPane(name string) {
	r.t.Helper()
	r.command("focus "+name+" from outside", func() { r.daemonFocus(sameTerm, 0, name) }, func() { r.daemonFocus(sameGuios, 1, name) })
}

func (r *sameRig) daemonFocus(session string, side int, name string) {
	r.t.Helper()
	for id, n := range r.names {
		p := r.st.Pane(id)
		guios := p != nil && r.st.Under(p.Session) == r.current()
		if n == name && guios == (side == 1) {
			if _, err := r.vc.Call("focus-window", map[string]any{"session": session, "window": id}); err != nil {
				r.t.Fatal(err)
			}
			return
		}
	}
	r.t.Fatalf("no pane %s", name)
}

// TestSameStripFocus moves the focus from outside the apps, with and without
// the scratch box over the strip. The strip shows the pane that takes it.
func TestSameStripFocus(t *testing.T) {
	r := sameSetup(t, 3)
	r.mode("scrolling")
	r.do("prev_window")
	r.focusPane("A")
	r.focusPane("C")
	r.do("prev_window")
	r.do("toggle_scratch")
	r.focusPane("A")
	r.do("toggle_scratch")
	r.focusPane("C")
	r.focusPane("A")
	r.do("toggle_scratch")
	r.do("toggle_scratch")
}

// TestSameStripAfterWorkspace goes to a different workspace and back. The strip
// is where it was.
func TestSameStripAfterWorkspace(t *testing.T) {
	r := sameSetup(t, 3)
	r.mode("scrolling")
	r.do("new_window")
	r.do("terminal_focus_left")
	for range 2 {
		r.do("switch_workspace_2")
		r.do("switch_workspace_1")
		r.do("terminal_focus_left")
	}
	r.do("switch_workspace_2")
	r.do("new_window")
	r.do("switch_workspace_1")
}

// TestSameScratch shows, fills, hides and ends the scratch terminal in both
// apps, over each layout.
func TestSameScratch(t *testing.T) {
	for _, mode := range []string{"bsp", "master-stack", "scrolling", "floating"} {
		t.Run(mode, func(t *testing.T) {
			r := sameSetup(t, 3)
			r.mode(mode)
			for _, id := range []string{"prev_window", "toggle_scratch", "toggle_scratch", "toggle_scratch", "new_window", "new_window", "pane.left", "swap_right", "toggle_zoom", "toggle_zoom",
				"next_window", "toggle_scratch", "toggle_scratch", "cycle_layout", "toggle_scratch", "toggle_scratch", "cycle_layout", "cycle_layout", "minimize_window", "window_prefix_float", "toggle_tiling", "workspace_prefix_move_2"} {
				r.do(id)
			}
			r.focusPane("A")
			r.focusPane("D")
			for _, id := range []string{"switch_workspace_2", "new_window", "toggle_scratch", "switch_workspace_1", "toggle_scratch", "close_window", "close_window", "close_window", "toggle_scratch", "toggle_scratch"} {
				r.do(id)
			}
		})
	}
}

func (r *sameRig) press(x, y float32) {
	r.t.Helper()
	r.command(fmt.Sprintf("press at %.2f,%.2f", x, y), func() {
		m := r.term
		msg := tea.Mouse{X: m.GetLeftMargin() + int(x*float32(m.GetContentWidth())), Y: m.GetTopMargin() + int(y*float32(m.GetUsableHeight())), Button: tea.MouseLeft}
		r.update(tea.MouseClickMsg(msg))
		r.update(tea.MouseReleaseMsg(msg))
		r.term.SyncStateToDaemon()
	}, func() {
		a := r.stageArea()
		r.tt.ClickAt(ui.Point{X: a.X + x*a.W, Y: a.Y + y*a.H})
	})
}

// TestSameScratchPointer presses inside the scratch box and around it. A press
// around it hides the box and gives the focus to the pane there.
func TestSameScratchPointer(t *testing.T) {
	for _, mode := range []string{"bsp", "scrolling", "floating"} {
		t.Run(mode, func(t *testing.T) {
			r := sameSetup(t, 3)
			r.mode(mode)
			for _, at := range []float32{0.04, 0.96} {
				r.do("toggle_scratch")
				r.do("new_window")
				r.click("D")
				r.press(at, 0.3)
			}
			r.do("switch_workspace_2")
			r.do("toggle_scratch")
			r.press(0.04, 0.3)
		})
	}
}

// TestSameScratchWalks runs generated steps in and around the scratch box in
// both apps, over each layout.
func TestSameScratchWalks(t *testing.T) {
	ids := []string{"toggle_scratch", "toggle_scratch", "toggle_scratch", "new_window", "new_window", "new_window", "close_window", "close_window", "terminal_focus_left", "terminal_focus_right", "pane.up", "pane.down",
		"next_window", "prev_window", "swap_left", "swap_right", "toggle_zoom", "cycle_layout", "minimize_window", "restore_all", "window_prefix_float", "switch_workspace_1", "switch_workspace_2"}
	for seed := range uint64(sameWalks()) {
		for _, mode := range []string{"bsp", "scrolling", "floating", "master-stack"} {
			t.Run(mode+"/"+strconv.FormatUint(seed, 10), func(t *testing.T) {
				r := sameSetup(t, 3)
				r.mode(mode)
				rnd := rand.New(rand.NewPCG(seed+1, 11))
				for range 24 {
					id := ids[rnd.IntN(len(ids))]
					v := r.guiosView()
					boxed := v.scratch != ""
					if id == "new_window" && len(v.panes) >= 5 || id == "close_window" && !boxed && len(v.panes) <= 2 || id == "minimize_window" && len(v.panes) <= 2 || id == "cycle_layout" && !boxed {
						continue
					}
					r.do(id)
				}
			})
		}
	}
}

func (r *sameRig) countedPanes() (n int) {
	for _, w := range r.st.Session(r.st.Selected.Peek()).Workspaces.Peek() {
		n += w.Panes
	}
	return n
}

// TestSameScratchCommands shows the scratch terminals and the popup of command
// entries, each with its own name, size and command.
func TestSameScratchCommands(t *testing.T) {
	r := sameSetupWith(t, 2, func(cfg *config.UserConfig) {
		cfg.Scratch.Width, cfg.Scratch.Height = "50%", "20"
		cfg.Keybindings.Command = append(cfg.Keybindings.Command,
			config.CommandBinding{Key: "alt+shift+y", Type: "scratch", Name: "notes", Description: "My notes", Command: "exec cat", Width: "60", Height: "50%"},
			config.CommandBinding{Key: "prefix+ctrl+y", Type: "scratch", Description: "Log"},
			config.CommandBinding{Key: "prefix+ctrl+x", Type: "scratch", Name: "bad", Description: "Bad", Command: "exit 3"})
	})
	for _, id := range []string{"toggle_scratch", "command:notes", "new_window", "toggle_scratch", "command:notes", "command:notes", "command:log", "command:notes", "close_window", "close_window", "command:log", "command:log", "command:notes", "command:notes"} {
		r.do(id)
	}
	if n := r.countedPanes(); n != 2 {
		t.Fatalf("the workspaces count %d panes with hidden scratch panes, want 2", n)
	}
	press := func(keys ...tea.KeyPressMsg) {
		t.Helper()
		r.command("keys", func() {
			for _, k := range keys {
				_, cmd := input.HandleInput(k, r.term)
				r.exec(cmd)
			}
		}, func() {
			for _, k := range keys {
				var mods ui.Modifiers
				for from, to := range map[tea.KeyMod]ui.Modifiers{tea.ModCtrl: ui.Ctrl, tea.ModAlt: ui.Alt, tea.ModShift: ui.Shift} {
					if k.Mod&from != 0 {
						mods |= to
					}
				}
				if key := map[rune]ui.Key{'b': ui.KeyB, 'y': ui.KeyY}[k.Code]; !r.router.Key(r.st.Active().Focus.Peek(), mods, key) {
					t.Fatalf("guios does not take the key %s", k)
				}
			}
		})
	}
	press(tea.KeyPressMsg{Code: 'y', Mod: tea.ModAlt | tea.ModShift})
	press(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	said := func(want string) {
		t.Helper()
		if !r.tt.HasText(want) {
			t.Errorf("guios does not say %q: %q", want, r.tt.Texts())
		}
		if !slices.ContainsFunc(r.term.Notifications, func(n tuiapp.Notification) bool { return n.Message == want }) {
			t.Errorf("the terminal does not say %q", want)
		}
	}
	r.do("workspace_prefix_move_2")
	said("A scratch pane stays in its scratch group.")
	r.do("command:notes")
	r.do("command:bad")
	said("The command Bad stopped with exit code 3.")
}

// TestSameScratchAround uses the parts of the window around the box: the
// picture in picture, the window list, a zoomed pane under the box, a minimize
// from the menu and a window that changes size.
func TestSameScratchAround(t *testing.T) {
	r := sameSetup(t, 3)
	for _, id := range []string{"toggle_pip", "prev_window", "toggle_scratch", "new_window", "toggle_pip", "toggle_scratch", "toggle_scratch", "toggle_pip", "toggle_scratch",
		"toggle_zoom", "toggle_scratch", "next_window", "toggle_scratch", "toggle_zoom", "toggle_scratch"} {
		r.do(id)
		t.Logf("picture in picture: %q", r.guiosView().pip)
	}
	r.do("toggle_scratch")
	focus := r.st.Active().Focus.Peek()
	r.tt.Type("typed in the box")
	r.waitFor(func() bool {
		raw, err := r.vc.Call("capture-pane", map[string]any{"session": sameGuios, "window": focus})
		return err == nil && strings.Contains(string(raw), "typed in the box")
	})
	r.do("toggle_scratch")
	r.resize(900, 600)
	r.do("terminal_focus_left")
	r.resize(1152, 744)
	r.do("toggle_scratch")
}

func (r *sameRig) waitFor(ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); {
		if time.Now().After(end) {
			r.t.Fatalf("after %s: it did not happen", strings.Join(r.steps, ", "))
		}
		r.pump(50 * time.Millisecond)
	}
}
