package app

import (
	"image"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/motion"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
)

type tourState struct {
	on     bool
	def    tour.Tour
	steps  []tour.Step
	view   kit.Tour
	frame  *ui.Frame
	at     int
	mark   tourMark
	base   map[string]bool
	moving bool
	typed  bool
	wake   time.Time
}

type tourMark struct {
	panes     int
	focus     string
	workspace int
}

type tourPage struct {
	name  string
	open  func(m *OS) tea.Cmd
	is    func(m *OS) bool
	close func(m *OS)
}

var tourPages []tourPage

func init() {
	tourPages = []tourPage{
		{
			name: "palette",
			open: (*OS).OpenCommandPalette,
			is:   func(m *OS) bool { return m.ShowCommandPalette },
			close: func(m *OS) {
				m.CloseCommandPalette()
			},
		},
		{
			name:  "menu",
			is:    func(m *OS) bool { return m.PrefixActive },
			close: func(m *OS) { m.SetMenuState(MenuState{}) },
		},
		{
			name:  "help",
			open:  func(m *OS) tea.Cmd { m.ShowHelp = true; return nil },
			is:    func(m *OS) bool { return m.ShowHelp },
			close: func(m *OS) { m.ShowHelp = false },
		},
		{
			name:  "files",
			open:  (*OS).OpenFilesView,
			is:    func(m *OS) bool { return m.explorer.open },
			close: (*OS).CloseFilesView,
		},
		{
			name:  "agents",
			open:  func(m *OS) tea.Cmd { m.OpenInbox(""); return nil },
			is:    func(m *OS) bool { return m.ShowInbox },
			close: (*OS).CloseInbox,
		},
	}
}

// TourOpen reports whether a tour is on the screen.
func (m *OS) TourOpen() bool { return m.tour.on && m.tour.view.IsOpen() }

// StartTour shows the tour with this id on the screen. It changes nothing but
// the page the tour needs, and puts that back at the end.
func (m *OS) StartTour(id string) tea.Cmd {
	def, ok := tour.Find(id)
	if !ok {
		m.ShowNotification("There is no tour with the name "+id+".", "error", m.Settings.NotificationDuration)
		return nil
	}
	view := kit.Tour{ID: hit.Key("tour"), Name: "tour"}
	if !view.Fits(m.GetRenderWidth(), m.GetRenderHeight()) {
		m.ShowNotification("The window is too small for a tour. Make it larger and try again.", "info", m.Settings.NotificationDuration)
		return nil
	}
	m.endTour()
	t := tourState{on: true, def: def, view: view, at: -1, base: map[string]bool{}, moving: true}
	for _, s := range def.Steps {
		if !m.tourIf(s.If) {
			continue
		}
		t.steps = append(t.steps, s)
		t.view.Steps = append(t.view.Steps, kit.TourStep{
			Title: s.Title, Around: s.Around, Hold: time.Duration(s.HoldMs) * time.Millisecond,
		})
	}
	for _, p := range tourPages {
		t.base[p.name] = p.is(m)
	}
	t.view.Start(time.Now())
	m.tour = t
	return m.tourEnter()
}

func (m *OS) tourIf(cond string) bool {
	switch cond {
	case "panes":
		return m.GetFocusedWindow() != nil
	case "no-panes":
		return m.GetFocusedWindow() == nil
	case "menu":
		return m.Settings.WhichKeyEnabled
	case "tiled":
		return m.AutoTiling
	case "floating":
		return !m.AutoTiling
	}
	return true
}

func (m *OS) tourText(text string) (string, bool) {
	var b strings.Builder
	all := true
	for {
		before, rest, ok := strings.Cut(text, "{")
		b.WriteString(before)
		if !ok {
			return b.String(), all
		}
		action, after, _ := strings.Cut(rest, "}")
		if keys := m.tourKeys(action); len(keys) > 0 {
			b.WriteString("`" + strings.Join(keys, "` then `") + "`")
		} else {
			b.WriteString("the key you set for it")
			all = false
		}
		text = after
	}
}

func (m *OS) tourKeys(action string) []string {
	switch action {
	case "leader":
		return []string{config.KeyLabel(m.Settings.LeaderKey)}
	case "other_pane":
		return m.tourKeys(m.tourOtherPane())
	}
	reg := m.KeybindRegistry
	if reg == nil {
		reg = config.DefaultKeybindRegistry()
	}
	best, rank := "", 0
	for _, b := range reg.Bindings() {
		if b.Action != action || b.Unbound || b.Shadowed || b.Press == "" {
			continue
		}
		at := 1
		switch {
		case b.Scope == config.ScopeGlobal:
			at = 3
		case strings.HasPrefix(b.Scope, config.ScopePrefix):
			at = 2
		case b.Scope != config.ScopeWindowMode:
			continue
		}
		if at > rank {
			best, rank = b.Press, at
		}
	}
	keys := strings.Fields(best)
	for i := range keys {
		keys[i] = config.KeyLabel(keys[i])
	}
	return keys
}

func (m *OS) tourOtherPane() string {
	f := m.GetFocusedWindow()
	if f == nil || !m.AutoTiling {
		return "prefix_next_window"
	}
	for _, w := range m.Windows {
		if w == nil || w == f || w.Workspace != m.CurrentWorkspace || w.Minimized || w.IsFloating {
			continue
		}
		switch {
		case w.X+w.Width <= f.X:
			return "terminal_focus_left"
		case w.X >= f.X+f.Width:
			return "terminal_focus_right"
		case w.Y+w.Height <= f.Y:
			return "focus_up"
		case w.Y >= f.Y+f.Height:
			return "focus_down"
		}
	}
	return "prefix_next_window"
}

func (m *OS) tourMark() tourMark {
	return tourMark{panes: len(m.Windows), focus: m.GetFocusedWindowID(), workspace: m.CurrentWorkspace}
}

func (m *OS) tourDid(wait string) bool {
	was := &m.tour.mark
	switch wait {
	case "pane":
		return len(m.Windows) > was.panes
	case "focus":
		id := m.GetFocusedWindowID()
		return id != "" && id != was.focus
	case "menu":
		return m.PrefixActive && !m.whichKeyRect.Empty()
	case "palette":
		return m.ShowCommandPalette
	case "workspace":
		return m.CurrentWorkspace != was.workspace
	}
	return false
}

func (m *OS) tourTarget(name string) kcell.Rect {
	var r image.Rectangle
	switch {
	case m.tour.view.Waits() && m.PrefixActive && !m.whichKeyRect.Empty():
		r = m.whichKeyRect
	case name == "":
	case name == "desk":
		left, top := m.GetLeftMargin(), m.GetTopMargin()
		r = image.Rect(left, top, left+m.GetContentWidth(), top+m.GetUsableHeight())
	case name == "dock":
		r = m.helpDockBand()
		if m.Settings.DockbarPosition == "top" {
			r.Max.Y = min(r.Max.Y, r.Min.Y+1)
		} else {
			r.Min.Y = max(r.Min.Y, r.Max.Y-1)
		}
	case name == "pane":
		if w := m.GetFocusedWindow(); w != nil {
			r, _, _ = m.helpPaneRects(w)
		}
	case name == "menu":
		r = m.whichKeyRect
	default:
		for _, c := range m.buildHelpComponents() {
			if c.id == name {
				r = c.rect
				break
			}
		}
	}
	r = r.Intersect(image.Rect(0, 0, m.GetRenderWidth(), m.GetRenderHeight()))
	return kcell.Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()}
}

func (m *OS) tourEnter() tea.Cmd {
	t := &m.tour
	if t.at == t.view.At {
		return nil
	}
	t.at, t.moving, t.typed = t.view.At, true, false
	cmd := m.tourPage(t.steps[t.at].Page)
	t.mark = m.tourMark()
	text, keys := m.tourText(t.steps[t.at].Text)
	t.view.Steps[t.at].Text = text
	t.view.Steps[t.at].Wait = t.steps[t.at].Wait != "" && keys
	m.helpInvalidate()
	return cmd
}

func (m *OS) tourPage(want string) tea.Cmd {
	var cmd tea.Cmd
	for _, p := range tourPages {
		if p.name != want && p.is(m) {
			p.close(m)
		}
	}
	for _, p := range tourPages {
		if p.name == want && !p.is(m) && p.open != nil {
			cmd = p.open(m)
		}
	}
	return cmd
}

func (m *OS) endTour() tea.Cmd {
	t := &m.tour
	if !t.on || !t.view.IsOpen() {
		return nil
	}
	var cmds []tea.Cmd
	for _, p := range tourPages {
		switch is := p.is(m); {
		case is && !t.base[p.name]:
			p.close(m)
		case !is && t.base[p.name] && p.open != nil:
			cmds = append(cmds, p.open(m))
		}
	}
	now := time.Now()
	t.view.Close(now)
	t.moving = true
	if !t.view.Visible(now) {
		m.tour = tourState{}
	}
	m.helpInvalidate()
	return tea.Batch(cmds...)
}

func (m *OS) tourAct(a ui.Action) (tea.Cmd, bool) {
	switch a.Kind {
	case ui.None:
		return nil, false
	case ui.Select:
		return m.tourEnter(), true
	case ui.Dismiss:
		return m.endTour(), true
	case ui.Activate:
		return m.endTour(), true
	}
	return nil, true
}

func (m *OS) tourShows() bool {
	return m.tour.on && !m.screensaver.active && m.tour.view.Fits(m.GetRenderWidth(), m.GetRenderHeight())
}

func (m *OS) tourMoves() bool {
	return m.tourShows() && (m.tour.moving || !m.tour.wake.IsZero())
}

func (m *OS) tourEvery() time.Duration {
	if m.tour.moving {
		return config.OverlayFadeFrame
	}
	return max(time.Until(m.tour.wake), config.OverlayFadeFrame)
}

func (m *OS) stepTour(now time.Time) (bool, tea.Cmd) {
	t := &m.tour
	if !t.view.Visible(now) {
		m.tour = tourState{}
		m.helpInvalidate()
		return true, nil
	}
	cmd, _ := m.tourAct(t.view.Advance(now))
	return true, cmd
}

func (m *OS) syncTour() {
	t := &m.tour
	if !t.on || !t.view.IsOpen() || t.at < 0 {
		return
	}
	s := &t.steps[t.at]
	if t.view.Waits() && m.whichKeyRect.Empty() && m.whichKeyShows() {
		_, m.whichKeyRect = m.placeWhichKey()
	}
	if t.view.Waits() && m.tourDid(s.Wait) {
		t.view.Did(time.Now())
		t.moving = true
	}
	if r := m.tourTarget(s.Target); r != t.view.Steps[t.at].Target {
		t.view.Steps[t.at].Target = r
		t.moving = true
	}
}

func (m *OS) drawTour(c *frameCanvas, now time.Time) {
	t := &m.tour
	pal := m.overlayUI()
	th := kitlook.Theme(pal)
	if t.frame == nil {
		t.frame = ui.NewFrame(1, 1, th)
		t.frame.Shared = true
	}
	f := t.frame
	f.Buf, f.Theme = &c.Buffer, th
	f.Glyph = kitlook.Glyphs(!m.Settings.NerdFontsOff())
	f.Look = chromekit.CurrentLook()
	f.Motion = motion.Off
	if m.Settings.MotionOn(config.AspectOverlays) {
		f.Motion = motion.Full
	}
	if t.view.IsOpen() && t.at >= 0 {
		t.view.Steps[t.at].Target = m.tourTarget(t.steps[t.at].Target)
	}
	f.Begin(now)
	t.view.Draw(f, kcell.Rect{W: c.W, H: c.H})
	at, _, ok := f.End()
	t.moving, t.wake = false, time.Time{}
	if ok {
		t.wake = at
	}
	if !t.view.Visible(now) {
		t.moving = true
	}
}

// TourInput gives a message to the tour on the screen. It reports whether the
// tour took it. On a step the person does, their keys go on to the app.
func (m *OS) TourInput(msg tea.Msg) (tea.Cmd, bool) {
	if !m.TourOpen() || !m.tourShows() {
		return nil, false
	}
	t := &m.tour
	waits := t.view.Waits()
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if waits && m.PrefixActive {
			switch msg.String() {
			case "esc":
				m.SetMenuState(MenuState{})
				return nil, true
			case "enter":
				m.SetMenuState(MenuState{})
			default:
				return nil, false
			}
		}
		if waits && (m.AnyModalKeyOwner() || t.typed) {
			t.typed = t.typed && msg.String() != "enter"
			return nil, false
		}
		cmd, taken := m.tourAct(t.view.Update(ui.Event{Kind: ui.KeyEvent, Key: msg.String(), Text: msg.Text}))
		if !taken && m.Mode == TerminalMode && msg.Text != "" {
			t.typed = true
		}
		return cmd, taken
	case tea.PasteMsg:
		return nil, !waits
	case tea.MouseMotionMsg:
		f := t.frame
		if f == nil {
			return nil, true
		}
		r, _ := f.Hits.At(msg.X, msg.Y)
		if r.ID != f.Hover {
			f.Hover = r.ID
			m.helpInvalidate()
		}
		return nil, r.ID != 0 || !waits
	case tea.MouseClickMsg:
		return m.tourMouse(msg.X, msg.Y, tea.Mouse(msg).Button, ui.Press)
	case tea.MouseReleaseMsg:
		return nil, !waits
	case tea.MouseWheelMsg:
		return m.tourMouse(msg.X, msg.Y, tea.MouseNone, ui.Wheel)
	case StripTouchMsg:
		return nil, !waits
	}
	return nil, false
}

func (m *OS) tourMouse(x, y int, b tea.MouseButton, a ui.MouseAction) (tea.Cmd, bool) {
	e := ui.Mouse{X: x, Y: y, Action: a, Count: 1}
	if b == tea.MouseLeft {
		e.Button = ui.Left
	}
	return m.tourAct(m.tour.view.Update(ui.Event{Kind: ui.MouseEvent, Mouse: e}))
}

func (m *OS) tours() []tour.Tour {
	all := tour.All()
	if m.agentsSeen() {
		return all
	}
	return slices.DeleteFunc(all, func(t tour.Tour) bool { return t.Agents })
}

func (m *OS) tourPaletteItems() []CommandPaletteItem {
	var out []CommandPaletteItem
	for _, t := range m.tours() {
		out = append(out, CommandPaletteItem{
			Name:     "Show me around: " + strings.ToLower(t.Title[:1]) + t.Title[1:],
			Also:     "tour, guide, learn, tutorial, " + t.About,
			Category: "Session",
			Action:   func(m *OS) (*OS, tea.Cmd) { return m, m.StartTour(t.ID) },
		})
	}
	return out
}
