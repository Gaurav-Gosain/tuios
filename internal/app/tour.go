package app

import (
	"errors"
	"image"
	"os"
	"slices"
	"strconv"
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
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/learn/lessons"
	"github.com/Gaurav-Gosain/tuios/internal/releasenotes"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
)

type tourState struct {
	on     bool
	def    *tour.Tour
	steps  []tour.Step
	view   kit.Tour
	frame  *ui.Frame
	at     int
	mark   tourMark
	base   [len(tourPages)]bool
	moving bool
	typed  bool
	away   bool
	hid    bool
	press  bool
	look   tourLook
	wake   time.Time
}

type tourLook struct {
	config *config.UserConfig
	leader string
	button string
	simple bool
	inTmux bool
}

type tourMark struct {
	panes     int
	focus     string
	workspace int
	layout    string
}

var (
	tourPages = [...]string{"palette", "menu", "help", "files", "agents", "review", "sessions", "copy"}

	tourSet      func(m *OS, page string, open bool) tea.Cmd
	tourPractice func(m *OS, track string) tea.Cmd
)

func init() {
	tourPractice, tourSet = (*OS).practiceTour, (*OS).setTourPage
}

func (m *OS) tourShown(page string) bool {
	switch page {
	case "palette":
		return m.ShowCommandPalette
	case "menu":
		return m.PrefixActive || m.tourMenu() != nil
	case "help":
		return m.ShowHelp
	case "files":
		return m.explorer.open
	case "agents":
		return m.ShowInbox
	case "review":
		return m.review.open || m.review.pending
	case "sessions":
		return m.GotoPickerOpen()
	case "copy":
		return m.GetFocusedWindow().InCopyMode()
	}
	return false
}

func (m *OS) setTourPage(page string, open bool) (cmd tea.Cmd) {
	switch page {
	case "palette":
		if open {
			return m.OpenCommandPalette()
		}
		m.CloseCommandPalette()
	case "menu":
		if !open {
			m.SetMenuState(MenuState{})
			if m.tourMenu() != nil {
				m.CloseContextMenu()
			}
		}
	case "help":
		m.ShowHelp = open
	case "files":
		if open {
			return m.OpenFilesView()
		}
		m.CloseFilesView()
	case "agents":
		if open {
			m.OpenInbox("")
		} else {
			m.CloseInbox()
		}
	case "review":
		if open {
			cmd, _ = m.ReviewFocusedPane()
		} else {
			m.CloseReview()
		}
	case "sessions":
		if open {
			m.OpenSessionSwitcher()
		} else {
			m.CloseGotoPicker()
		}
	case "copy":
		if open {
			m.EnterCopyModeFocused()
			break
		}
		m.ExitMultiCopyMode()
		if w := m.GetFocusedWindow(); w.InCopyMode() {
			w.ExitCopyMode()
		}
	case "look":
		if m.explorer.open && m.explorer.look {
			return m.FilesToggleLook()
		}
	case "scratch":
		m.leaveScratchView()
	case "trip":
		if m.tour.away && m.CurrentWorkspace != m.tour.mark.workspace {
			m.switchToWorkspace(m.tour.mark.workspace, -1)
		}
	}
	return cmd
}

// TourOpen reports whether a tour is on the screen.
func (m *OS) TourOpen() bool { return m.tour.on && m.tour.view.IsOpen() }

// TourCommand is the remote command that tuios tour sends. Its argument is the
// id of the tour.
const TourCommand = "Tour"

// StartTour shows the tour with this id on the screen, or says why not. It
// changes nothing but the page the tour needs, and puts that back at the end.
func (m *OS) StartTour(id string) tea.Cmd {
	cmd, err := m.startTour(id)
	if err != nil {
		m.ShowNotification(err.Error(), "info", m.Settings.NotificationDuration)
	}
	return cmd
}

var tourTooSmall = "The window is too small for a tour. Make it larger and try again."

func (m *OS) startTour(id string) (tea.Cmd, error) {
	def := tour.Find(id)
	view := kit.Tour{ID: hit.Key("tour"), Name: "tour"}
	switch {
	case def == nil:
		return nil, errfmt.Errorf(tourUnknown, id)
	case !view.Fits(m.GetRenderWidth(), m.GetRenderHeight()):
		return nil, errors.New(tourTooSmall)
	case !m.tourIf(def.Needs):
		return nil, errors.New(tourNeeds[def.Needs])
	}
	m.endTour()
	m.dropTourOffer()
	t := tourState{on: true, def: def, view: view, at: -1, moving: true}
	for _, s := range def.Steps {
		if !m.tourIf(s.If) {
			continue
		}
		t.steps = append(t.steps, s)
		t.view.Steps = append(t.view.Steps, kit.TourStep{
			Title: s.Title, Around: s.Around, Hold: time.Duration(s.HoldMs) * time.Millisecond,
		})
	}
	t.view.Steps[0].Note = def.Note
	if def.Track != "" {
		last := &t.view.Steps[len(t.view.Steps)-1]
		last.Action, last.ActionKey = "Practice", "p"
	}
	for i, p := range tourPages {
		t.base[i] = m.tourShown(p)
	}
	t.view.Start(time.Now())
	m.tour = t
	return m.tourEnter(), nil
}

func (m *OS) tourRemote(args []string, requestID string) tea.Cmd {
	var cmd tea.Cmd
	var err error
	said, data := "command executed", map[string]any{}
	if len(args) == 0 {
		var ids []string
		for _, t := range m.tours() {
			ids = append(ids, t.ID)
		}
		data["tours"] = strings.Join(ids, " ")
	} else if cmd, err = m.startTour(args[0]); err != nil {
		said = err.Error()
	}
	if m.DaemonClient != nil && requestID != "" {
		_ = m.DaemonClient.SendCommandResultWithData(requestID, err == nil, said, data)
	}
	return cmd
}

var tourNeeds = map[string]string{
	"panes":  "This tour needs a pane. Open one and try again.",
	"daemon": "This tour needs a tuios session. Type tuios to start one.",
	"agents": "This tour needs an agent. Start one and try again.",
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
	case "agents":
		return m.agentsSeen()
	case "daemon":
		return m.IsDaemonSession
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
		return m.tourLeader([]string{config.KeyLabel(m.Settings.LeaderKey)})
	case "workspace":
		return []string{strconv.Itoa(m.CurrentWorkspace)}
	case "other_pane":
		return m.tourKeys(m.tourOtherPane())
	case "this_workspace":
		return m.tourKeys("workspace_prefix_switch_" + strconv.Itoa(m.CurrentWorkspace))
	case "other_workspace":
		return m.tourKeys("workspace_prefix_switch_" + strconv.Itoa(m.tourOtherWorkspace()))
	case "move_workspace":
		return m.tourKeys("workspace_prefix_move_" + strconv.Itoa(m.tourOtherWorkspace()))
	}
	if name, ok := strings.CutPrefix(action, "button:"); ok {
		return m.tourButton(name)
	}
	reg := m.KeybindRegistry
	if reg == nil {
		reg = config.DefaultKeybindRegistry()
	}
	best, rank, scope := "", 0, ""
	for _, b := range reg.Bindings() {
		if b.Action != action || b.Unbound || b.Shadowed || b.Press == "" ||
			strings.HasPrefix(b.Press, config.OpenMenuPrefix) || strings.HasPrefix(b.Press, config.EnterModePrefix) {
			continue
		}
		at := 1
		switch {
		case b.Scope == config.ScopeGlobal:
			at = 3
		case strings.HasPrefix(b.Scope, config.ScopePrefix):
			at = 2
		case !slices.Contains(tourScopes, b.Scope), b.Scope == config.ScopeWindowMode && m.Settings.NoWindowMode:
			continue
		}
		if at > rank {
			best, rank, scope = b.Press, at, b.Scope
		}
	}
	keys := strings.Fields(best)
	for i := range keys {
		keys[i] = config.KeyLabel(keys[i])
	}
	if scope == config.ScopeWindowMode && m.Mode == TerminalMode && action != "prefix_exit_mode" {
		leave := m.tourKeys("prefix_exit_mode")
		if len(leave) == 0 {
			return nil
		}
		return append(leave, keys...)
	}
	return m.tourLeader(keys)
}

func (m *OS) tourLeader(keys []string) []string {
	if len(keys) > 0 && m.welcomeInTmux() && keys[0] == config.KeyLabel(m.Settings.LeaderKey) {
		return append([]string{keys[0]}, keys...)
	}
	return keys
}

func (m *OS) tourButton(label string) []string {
	for _, h := range m.dockCustomHits {
		if i := h.Button - 1; i >= 0 && i < len(dockButtons) && dockButtons[i].label == label {
			if h.X1-h.X0 < len(label) {
				label = m.dockButtonIcon(i)
			}
			return []string{label}
		}
	}
	return nil
}

func (m *OS) tourMenu() *ContextMenu {
	if cm := m.ContextMenu; cm != nil && cm.Target == CtxTargetDock {
		return cm
	}
	return nil
}

func (m *OS) tourWords() {
	t := &m.tour
	s := &t.steps[t.at]
	text, ok := "", false
	if m.Settings.Simple && s.Mouse != "" {
		text, ok = m.tourText(s.Mouse)
	}
	if !ok {
		text, ok = m.tourText(s.Text)
	}
	if !ok {
		text = "You have no key for this."
		if find, ok := m.tourText("Press {command_palette} to find it by name."); ok {
			text += " " + find
		}
	}
	t.view.Steps[t.at].Text = text
	t.look = m.tourLook()
}

func (m *OS) tourLook() tourLook {
	l := tourLook{leader: m.Settings.LeaderKey, simple: m.Settings.Simple, inTmux: m.welcomeInTmux()}
	if m.KeybindRegistry != nil {
		l.config = m.KeybindRegistry.GetConfig()
	}
	if l.simple {
		l.button = strings.Join(m.tourButton("Split"), "")
	}
	return l
}

var tourScopes = []string{config.ScopeWindowMode, config.ScopeCopyMode, config.ScopeFiles, config.ScopeInbox, config.ScopeReview}

func (m *OS) tourOtherWorkspace() int {
	if m.CurrentWorkspace == 1 {
		return 2
	}
	return 1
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
	return tourMark{panes: len(m.Windows), focus: m.GetFocusedWindowID(), workspace: m.CurrentWorkspace, layout: m.tourLayout()}
}

func (m *OS) tourLayout() string {
	if !m.AutoTiling {
		return ""
	}
	return m.LayoutModeName()
}

func (m *OS) tourTrip(away bool) bool {
	back := m.tour.away && m.CurrentWorkspace == m.tour.mark.workspace
	m.tour.away = m.tour.away || away
	return back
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
		return m.PrefixActive && !m.whichKeyRect.Empty() || m.tourMenu() != nil
	case "trip":
		return m.tourTrip(m.CurrentWorkspace != was.workspace && !m.InScratchView())
	case "scratch":
		return m.tourTrip(m.InScratchView())
	case "layout":
		return m.tourLayout() != was.layout
	case "search":
		w := m.GetFocusedWindow()
		return w.InCopyMode() && w.CopyMode.State != terminal.CopyModeSearch && w.CopyMode.Search.String() != ""
	case "select":
		w := m.GetFocusedWindow()
		held := w.InCopyMode() && w.CopyMode.State.InVisual()
		did := m.tour.away && !held
		m.tour.away = m.tour.away || held
		return did
	case "chosen":
		open := m.tourShown("sessions")
		did := m.tour.away && !open
		m.tour.away = m.tour.away || open
		return did
	case "look":
		return m.explorer.open && m.explorer.look
	case "two":
		return m.explorer.open && m.filesTabCur().shown()
	}
	return m.tourShown(wait)
}

func (m *OS) tourTyping() bool {
	w := m.GetFocusedWindow()
	return m.tour.typed || m.ShowCommandPalette || m.ShowLauncher || m.gotoPicker.open || m.prompt.req != nil ||
		m.FilesViewPrompt() || m.RenameKind != RenameNone || m.filePrompt.Kind != filePromptNone ||
		m.ShowInbox && m.InboxReplyOpen() || m.review.open && m.ReviewEditing() ||
		w.InCopyMode() && w.CopyMode.State == terminal.CopyModeSearch
}

func (m *OS) tourLeave() tea.Cmd {
	t := &m.tour
	if t.at < 0 || t.at >= len(t.steps) {
		return nil
	}
	var cmd tea.Cmd
	switch wait := t.steps[t.at].Wait; wait {
	case "look", "scratch", "trip":
		cmd = tourSet(m, wait, false)
	}
	t.away = false
	return cmd
}

func (m *OS) tourTarget(name string) (_ kcell.Rect, panel bool) {
	var r image.Rectangle
	free := m.tour.view.Steps[m.tour.at].Wait || m.tour.steps[m.tour.at].Page == ""
	switch {
	case free && m.PrefixActive && !m.whichKeyRect.Empty():
		r = m.whichKeyRect
		panel = r.Min.X < 52 && r.Min.Y < 8
	case free && m.tourMenu() != nil:
		for _, h := range m.hits.slots[hitMenu].hits {
			r = r.Union(image.Rect(h.rect.X0, h.rect.Y0, h.rect.X1, h.rect.Y1))
		}
		r, panel = r.Inset(-1), true
	case free && m.InScratchView():
		box, _, _ := m.scratchRegion()
		r, panel = image.Rect(box.X, box.Y, box.X+box.W, box.Y+box.H), true
	case name == "panel", free && m.tour.steps[m.tour.at].Page == "" && len(m.OverlayHits) > 0:
		panel = true
		if n := len(m.OverlayHits); n > 0 {
			h := &m.OverlayHits[n-1]
			r = image.Rect(h.OriginX, h.OriginY, h.OriginX+h.Geo.Width, h.OriginY+h.Geo.Height)
		}
	case strings.HasPrefix(name, "files-"):
		if m.explorer.open {
			sd := m.filesCur()
			r = image.Rect(sd.box.x, sd.box.y, sd.box.x+sd.box.w, sd.box.y+sd.box.h)
			if name == "files-machine" {
				r.Max.Y = sd.crumbsY + 2
			}
			if b := m.explorer.lookBox; name == "files-look" && m.explorer.look {
				r = image.Rect(b.x, b.y, b.x+b.w, b.y+b.h)
			}
			r.Min.Y--
		}
	case strings.HasPrefix(name, "review-"):
		if m.review.open && m.review.diff != nil {
			w, _, list, _, rows := m.reviewLayout()
			r = image.Rect(1, 2, list+3, 4+rows)
			if name == "review-diff" {
				r = image.Rect(list+4, 2, w-1, 4+rows)
			}
		}
	case strings.HasPrefix(name, "agents-"):
		if m.ShowInbox {
			b := m.Inbox.ck.regionBox[ckRegionList]
			if talk := m.Inbox.ck.regionBox[ckRegionFocus]; name == "agents-talk" && talk.shown() {
				b = talk
			}
			r = image.Rect(b.x0, b.y0, b.x1, b.y1)
		}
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
			left := m.GetLeftMargin()
			r = r.Intersect(image.Rect(left, r.Min.Y, left+m.GetContentWidth(), r.Max.Y))
		}
	case name == "menu":
		r = m.whichKeyRect
	default:
		id := map[string]string{"workspaces": "dock/workspaces", "sidebar": "rail"}[name]
		for _, c := range m.buildHelpComponents() {
			if c.id == id {
				r = c.rect
				break
			}
		}
		switch {
		case name != "sidebar":
		case r.Min.X > 0:
			r.Min.X++
		default:
			r.Max.X--
		}
	}
	r = r.Intersect(image.Rect(0, 0, m.GetRenderWidth(), m.GetRenderHeight()))
	return kcell.Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()}, panel
}

func (m *OS) tourEnter() tea.Cmd {
	t := &m.tour
	if t.at == t.view.At {
		return nil
	}
	left := m.tourLeave()
	t.at, t.moving, t.typed = t.view.At, true, false
	cmd := batchCmds(left, m.tourPage(t.steps[t.at].Page))
	t.mark = m.tourMark()
	m.tourWords()
	t.view.Steps[t.at].Wait = t.steps[t.at].Wait != ""
	m.helpInvalidate()
	return cmd
}

func (m *OS) tourPage(want string) tea.Cmd {
	for _, p := range tourPages {
		if p != want && m.tourShown(p) {
			tourSet(m, p, false)
		}
	}
	if want == "" || m.tourShown(want) {
		return nil
	}
	return tourSet(m, want, true)
}

func (m *OS) endTour() tea.Cmd {
	t := &m.tour
	if !t.on || !t.view.IsOpen() {
		return nil
	}
	cmds := []tea.Cmd{m.tourLeave()}
	for i, p := range tourPages {
		if m.tourShown(p) != t.base[i] {
			cmds = append(cmds, tourSet(m, p, t.base[i]))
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
		track := m.tour.def.Track
		cmd := m.endTour()
		if a.Text != "" {
			cmd = batchCmds(cmd, tourPractice(m, track))
		}
		return cmd, true
	}
	return nil, true
}

func (m *OS) tourShows() bool {
	return m.tour.on && !m.screensaver.active && !m.tourAside() && m.tour.view.Fits(m.GetRenderWidth(), m.GetRenderHeight())
}

func (m *OS) tourAside() bool {
	t := &m.tour
	over := t.at >= 0 && t.at < len(t.steps) && t.steps[t.at].Page == "" && t.steps[t.at].Wait == "" && m.AnyModalKeyOwner()
	return over || m.WelcomeQuestionShown() || m.dialogNow().kind != ""
}

func (m *OS) tourReads() bool {
	return m.TourOpen() && m.tourShows() && !m.PrefixActive && !m.tourTyping() &&
		(m.tour.steps[m.tour.at].Page != "" || !m.AnyModalKeyOwner())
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
	if aside := m.tourAside(); aside || t.hid {
		t.hid = aside
		t.moving = true
		m.helpInvalidate()
		if aside {
			return
		}
	}
	s := &t.steps[t.at]
	if m.whichKeyRect.Empty() && m.whichKeyShows() {
		_, m.whichKeyRect = m.placeWhichKey()
	}
	if t.view.Waits() && m.tourDid(s.Wait) {
		t.view.Did(time.Now())
		t.moving = true
	}
	v := &t.view.Steps[t.at]
	r, panel := m.tourTarget(s.Target)
	t.moving = t.moving || r != v.Target || panel != v.Panel
	v.Target, v.Panel = r, panel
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
		if t.look != m.tourLook() {
			m.tourWords()
		}
		v := &t.view.Steps[t.at]
		v.Target, v.Panel = m.tourTarget(t.steps[t.at].Target)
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
	desk := t.steps[t.at].Page == ""
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.PrefixActive {
			switch key := msg.String(); {
			case key == "esc":
				m.SetMenuState(MenuState{})
				return nil, true
			case waits && key == "enter":
				m.SetMenuState(MenuState{})
			default:
				return nil, false
			}
		}
		if m.tourTyping() || desk && m.AnyModalKeyOwner() {
			t.typed = t.typed && msg.String() != "enter"
			return nil, false
		}
		act := t.view.Update(ui.Event{Kind: ui.KeyEvent, Key: msg.String(), Text: msg.Text})
		if act.Kind == ui.Handled && (!desk || m.tourGlobal(msg.String())) {
			m.tourLetsGo()
			return nil, false
		}
		cmd, taken := m.tourAct(act)
		if !taken && m.Mode == TerminalMode && msg.Text != "" {
			t.typed = true
		}
		return cmd, taken
	case tea.PasteMsg:
		return nil, !waits && !m.tourTyping()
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
		return nil, r.ID != 0 || !waits && !t.press
	case tea.MouseClickMsg:
		cmd, taken := m.tourMouse(msg.X, msg.Y, tea.Mouse(msg).Button, ui.Press)
		t.press = !taken
		return cmd, taken
	case tea.MouseReleaseMsg:
		pressed := t.press
		t.press = false
		return nil, !waits && !pressed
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
	t := &m.tour
	act := t.view.Update(ui.Event{Kind: ui.MouseEvent, Mouse: e})
	if act.Kind == ui.Handled && t.frame != nil {
		card, _ := t.frame.Hits.At(x, y)
		at, dock := image.Pt(x, y), m.helpDockBand()
		lit := t.view.Steps[t.at].Target
		panel := t.steps[t.at].Page != "" || m.AnyModalKeyOwner()
		if card.ID == 0 && (at.In(dock) || panel || t.view.Waits() || at.In(image.Rect(lit.X, lit.Y, lit.X+lit.W, lit.Y+lit.H))) {
			if at.In(dock) && a == ui.Press {
				m.tourLetsGo()
			}
			return nil, false
		}
	}
	return m.tourAct(act)
}

func (m *OS) tourGlobal(key string) bool {
	return key == m.Settings.LeaderKey || m.KeybindRegistry != nil && m.KeybindRegistry.Action(config.TableGlobal, key) != ""
}

func (m *OS) tourLetsGo() {
	if t := &m.tour; t.at == len(t.steps)-1 && t.steps[t.at].Page == "" {
		m.queueSidebarCmd(m.endTour())
	}
}

func (m *OS) tours() []*tour.Tour {
	var out []*tour.Tour
	for _, t := range tour.All() {
		if !m.LearnMode && m.tourIf(t.Needs) {
			out = append(out, t)
		}
	}
	return out
}

func (m *OS) tourPaletteItems() []CommandPaletteItem {
	var out []CommandPaletteItem
	list := m.tours()
	if t := m.newsTour(); t != nil {
		list = append(list, t)
	}
	for i, t := range list {
		out = append(out, CommandPaletteItem{
			tour:     i + 1,
			Name:     tourPalettePrefix + strings.ToLower(t.Title[:1]) + t.Title[1:],
			Also:     tourPaletteWords + t.About,
			Category: "Session",
			Action:   func(m *OS) (*OS, tea.Cmd) { return m, m.StartTour(t.ID) },
		})
	}
	return out
}

const (
	tourPalettePrefix = "Show me around: "
	tourPaletteWords  = "tour, guide, learn, tutorial, "
)

func tourPaletteOrder(rows []CommandPaletteItem) {
	for i := range rows {
		for j := i + 1; rows[i].tour > 0 && j < len(rows); j++ {
			if t := rows[j].tour; t > 0 && t < rows[i].tour {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
	}
}

func (m *OS) newsTour() *tour.Tour {
	running, _ := buildIdentity()
	if _, ok := releasenotes.For(running); !ok || m.LearnMode {
		return nil
	}
	version, _ := releasenotes.Current()
	return tour.News(version)
}

const learnURL = "https://tuios.dev/learn?track="

func (m *OS) practiceTour(track string) tea.Cmd {
	exe, err := os.Executable()
	if err != nil || m.Client != ClientLocal || !slices.Contains(lessons.Terminal, track) {
		return m.OpenLink(learnURL + track)
	}
	m.tutor = tutorPane{asked: true, was: m.GetFocusedWindowID(), zoomed: m.zoomedWindow() != nil}
	m.AddWindow("tutor", exe, "tutor", "--has-keys", track)
	return nil
}

type tutorPane struct {
	asked, zoomed bool
	was, id       string
}

func (m *OS) syncTutor() {
	p := &m.tutor
	switch {
	case p.asked:
		if w := m.GetFocusedWindow(); w != nil && w.ID != p.was && m.EnterNest() {
			p.asked, p.id = false, w.ID
			if !w.Zoomed {
				m.ToggleZoom()
				m.SyncStateToDaemon()
			}
		}
	case p.id != "" && m.windowIndexByID(p.id) < 0:
		if w := m.zoomedWindow(); w != nil && w == m.GetFocusedWindow() && !p.zoomed {
			m.ToggleZoom()
			m.SyncStateToDaemon()
		}
		m.tutor = tutorPane{}
		m.LeaveNest()
	}
}

func (m *OS) toursOnStart(cfg *config.UserConfig, local bool) {
	m.queueTourOffer(cfg, local, m.newsTour())
}

func (m *OS) queueTourOffer(cfg *config.UserConfig, local bool, news *tour.Tour) {
	offer := ""
	if news != nil && !m.noticeSeen("tour\x00"+news.Version) {
		m.markNoticeSeen("tour\x00" + news.Version)
		offer = "new"
	}
	if cfg.FirstRun {
		offer = "start"
	}
	if local && (cfg.Startup.Tours == nil || *cfg.Startup.Tours) {
		m.tourOffer = offer
	}
}

func (m *OS) offerTour() {
	if m.welcomeAsk || m.GetFocusedWindow() == nil || m.AnyModalKeyOwner() || m.tour.on || len(m.Notifications) > 0 {
		return
	}
	id := m.tourOffer
	m.tourOffer = ""
	if notifLevelRank(m.Settings.NotificationLevel) > notifSeverityRank("info") {
		return
	}
	lead, ask := "New to tuios? ", "Press {command_palette} and type tour."
	if id == "new" {
		lead = "See what is new in one minute. "
	}
	if m.GetRenderWidth() < 100 {
		lead, ask = "New? ", "Press {command_palette}, type tour."
		if id == "new" {
			lead = "Updated. "
		}
	}
	how, ok := m.tourText(ask)
	if !ok || m.Settings.Simple {
		how = "Click for a tour."
	}
	m.showNotification(lead+strings.ReplaceAll(how, "`", ""), "info", "", 3*m.Settings.NotificationDuration, &NotifTarget{Tour: id}, 0, true)
}

func isTourOffer(t *NotifTarget) bool { return t != nil && t.Tour != "" }

func (m *OS) dropTourOffer() {
	m.Notifications = slices.DeleteFunc(m.Notifications, func(n Notification) bool { return isTourOffer(n.Target) })
}

func (m *OS) tourUpkeep() {
	if m.tourOffer != "" {
		m.offerTour()
	}
	if m.tutor != (tutorPane{}) {
		m.syncTutor()
	}
	m.syncTour()
}

// TourKey starts the tour of the Files page and of the review.
const TourKey = "?"

const tourHint = "tour"

var tourUnknown = "There is no tour with the name %s. Run tuios tour for a list."

// TourHere is the id of the tour of the page under the help, or of the section
// the help shows. It is empty when that has no tour.
func (m *OS) TourHere() string {
	id := "start"
	switch {
	case m.review.open:
		id = "review"
	case m.explorer.open:
		id = "files"
	case m.ShowInbox:
		id = "agents"
	default:
		if cats := m.HelpCategories(); m.ShowHelp && m.HelpCategory >= 0 && m.HelpCategory < len(cats) {
			switch cats[m.HelpCategory].Name {
			case "Workspaces", "Layout", "Tiling", "BSP":
				id = "workspaces"
			case HelpCategoryCopyMode:
				id = "copy"
			case HelpCategoryAgents:
				id = "agents"
			case HelpCategorySidebar:
				id = "sessions"
			}
		}
	}
	for _, t := range m.tours() {
		if t.ID == id {
			return id
		}
	}
	return ""
}
