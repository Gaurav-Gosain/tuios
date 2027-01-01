package app

import (
	"errors"
	"image"
	"os"
	"path/filepath"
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
	"tuios.dev/ui/token"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/learn/lessons"
	"github.com/Gaurav-Gosain/tuios/internal/releasenotes"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
)

type tourState struct {
	practice                 *session.Practice
	rows                     []session.SessionInfo
	on                       bool
	def                      *tour.Tour
	steps                    []tour.Step
	view                     kit.Tour
	frame                    *ui.Frame
	at                       int
	mark                     tourMark
	base                     [len(tourPages)]bool
	widthPref                int
	collapsed, hidden, shown bool
	pin                      string
	moving                   bool
	typed                    bool
	away                     bool
	hid                      bool
	press                    bool
	look                     tourLook
	wake                     time.Time
}

type tourLook struct {
	config *config.UserConfig
	leader string
	button string
	simple bool
	inTmux bool
}

type tourMark struct {
	panes               int
	focus               string
	workspace           int
	layout              string
	pos, size           image.Point
	cursor, width, side int
	zoom, hidden        bool
}

var (
	tourPages = [...]string{"palette", "menu", "help", "files", "agents", "review", "sessions", "copy", "rail", "settings", "keys", "theme", "copies"}

	tourSet      func(m *OS, page string, open bool) tea.Cmd
	tourPractice func(m *OS, track string) tea.Cmd
)

func init() {
	tourPractice, tourSet = (*OS).practiceTour, (*OS).setTourPage
}

func (m *OS) tourShown(page string) bool {
	switch page {
	case "rail":
		return m.SidebarFocused
	case "settings":
		return m.ShowSettings
	case "keys":
		return m.ShowKeybindManager
	case "theme":
		return m.ShowThemePicker
	case "copies":
		return m.TransfersOpen()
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
	case "rail":
		if open {
			m.EnterSidebarFocus()
		} else {
			m.ExitSidebarFocus()
		}
	case "settings":
		if open {
			m.OpenSettings()
		} else {
			m.CloseSettings()
		}
	case "keys":
		if open {
			m.OpenKeybindManager()
		} else {
			m.CloseKeybindManager()
		}
	case "theme":
		if open {
			m.OpenThemePicker()
		} else {
			return m.CancelThemePicker()
		}
	case "copies":
		if open {
			return m.OpenTransfers()
		}
		m.CloseTransfers()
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
	case !view.Fits(m.GetRenderWidth(), m.GetRenderHeight()), id == "manage" && (m.GetRenderWidth() < 50 || m.GetRenderHeight() < 20):
		return nil, errors.New(tourTooSmall)
	case !m.tourIf(def.Needs):
		return nil, errors.New(tourNeeds[def.Needs])
	}
	m.endTour()
	m.dropTourOffer()
	t := tourState{on: true, def: def, view: view, at: -1, moving: true}
	for _, s := range def.Steps {
		if !m.tourIf(s.If) || s.Target == "files-machine" && !m.tourIf("machines") {
			continue
		}
		t.steps = append(t.steps, s)
		t.view.Steps = append(t.view.Steps, kit.TourStep{
			Title: s.Title, Around: s.Around && s.Target != "title", Hold: time.Duration(s.HoldMs) * time.Millisecond,
		})
	}
	if len(t.steps) == 0 {
		return nil, errors.New(tourTooSmall)
	}
	if id == "manage" {
		t.practice = new(session.Practice)
		if err := t.practice.Start(); err != nil {
			return nil, err
		}
		t.rows = t.practice.Sessions()
		for i := range t.steps {
			step := &t.steps[i]
			v := &t.view.Steps[i]
			v.Hold = time.Second
			v.Required, v.ActionKey, v.Action = true, "enter", strings.ToUpper(step.Wait[:1])+step.Wait[1:]
		}
	}
	t.collapsed, t.widthPref, t.shown = m.SidebarCollapsed, m.SidebarWidthPref, m.Settings.SidebarEnabled
	t.hidden = m.explorer.hidden
	t.view.Steps[0].Note = def.Note
	if def.Track != "" && !m.LearnMode {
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
	"rail":   "The sidebar is unavailable. Enable it and use at least 60 columns.",
	"tile":   "Focus a tiled pane and try again.",
	"panes":  "This tour needs a pane. Open one and try again.",
	"daemon": "This tour needs a tuios session. Type tuios to start one.",
	"agents": "This tour needs an agent. Start one and try again.",
}

func (m *OS) tourIf(cond string) bool {
	switch cond {
	case "right":
		return m.SplitRefusal(layout.PreselectionRight) == nil
	case "down":
		return m.SplitRefusal(layout.PreselectionDown) == nil
	case "rail":
		return !m.NoRail && m.Settings.SidebarPosition != "hidden" && m.GetRenderWidth() >= 60
	case "tile":
		w := m.GetFocusedWindow()
		return m.AutoTiling && w != nil && !w.IsFloating && !w.IsScratch && !w.IsPopup && !w.Zoomed
	case "machines":
		return len(m.configuredHostNames()) > 0 || len(m.FederationHosts) > 1
	case "wide":
		return m.GetRenderWidth() >= filesLookSplitW
	case "unpinned":
		return m.PiPWindowID() == ""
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
	bindings := reg.Bindings()
	for i := range bindings {
		b := &bindings[i]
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

var tourScopes = []string{config.ScopeWindowMode, config.ScopeCopyMode, config.ScopeFiles, config.ScopeInbox, config.ScopeReview, config.ScopeSidebar, config.ScopeQuickLook, config.ScopeQuickLookIn, config.ScopeTransfers}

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
	mark := tourMark{panes: len(m.Windows), focus: m.GetFocusedWindowID(), workspace: m.CurrentWorkspace, layout: m.tourLayout(), cursor: m.SidebarCursor, width: m.GetSidebarWidth(), hidden: m.explorer.hidden}
	if w := m.GetFocusedWindow(); w != nil {
		mark.pos, mark.size, mark.zoom = image.Pt(w.X, w.Y), image.Pt(w.Width, w.Height), w.Zoomed
	}
	if m.explorer.open {
		mark.side = m.filesTabCur().focus
	}
	return mark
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
	if p := m.tour.practice; p != nil {
		return p.Done(wait)
	}
	was := &m.tour.mark
	w := m.GetFocusedWindow()
	switch wait {
	case "picked":
		return !m.GotoPickerOpen()
	case "resize":
		if i := m.windowIndexByID(was.focus); i >= 0 && !m.Resizing && !m.BorderResizing {
			pane := m.Windows[i]
			return image.Pt(pane.Width, pane.Height) != was.size
		}
		return false
	case "move":
		return w != nil && w.ID == was.focus && !m.Dragging && image.Pt(w.X, w.Y) != was.pos
	case "zoom":
		return w != nil && w.ID == was.focus && w.Zoomed != was.zoom
	case "float", "tile":
		return w != nil && w.ID == was.focus && w.IsFloating == (wait == "float")
	case "pin":
		if was.focus != "" && m.PiPWindowID() == was.focus {
			m.tour.pin = was.focus
			return true
		}
		return false
	case "toggle":
		if m.Settings.SidebarEnabled != m.tour.shown {
			m.tour.away = true
			return false
		}
		return m.tour.away
	case "row":
		row, ok := m.sidebarCursorRow()
		return m.SidebarCursor != was.cursor && ok && sidebarRowHasMenu(row)
	case "width":
		return !m.SidebarEdgeActive() && m.GetSidebarWidth() != was.width
	case "context":
		return m.ContextMenu != nil
	case "side":
		return m.explorer.open && m.filesTabCur().focus != was.side
	case "hidden":
		return m.explorer.open && m.explorer.hidden != was.hidden
	case "machine":
		return m.ShowHostPicker && m.HostPickerPurpose == HostPickerFilesSide
	case "line":
		return w.InCopyMode() && w.CopyMode.State == terminal.CopyModeVisualLine
	case "block":
		return w.InCopyMode() && w.CopyMode.State == terminal.CopyModeVisualBlock
	case "clear":
		return w.InCopyMode() && !w.CopyMode.State.InVisual()
	case "board":
		return m.ShowInbox && m.Inbox.ck.board
	case LayoutModeMasterStack, LayoutModeScrolling, LayoutModeBSP:
		return m.tourLayout() == wait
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
		return m.tour.away
	case "picture", "markdown", "code":
		return m.explorer.look && m.quickLook.open && tourFileKind(m.quickLook.target.name) == wait
	case "look":
		return m.explorer.open && m.explorer.look
	case "two":
		return m.explorer.open && m.filesTabCur().shown()
	}
	return m.tourShown(wait)
}

// TourCopied reports a completed selection in copy mode.
func (m *OS) TourCopied() {
	if m.TourOpen() && m.tour.steps[m.tour.at].Wait == "select" {
		m.tour.away = true
	}
}

func (m *OS) tourTyping() bool {
	w := m.GetFocusedWindow()
	return m.tour.typed || m.ShowCommandPalette || m.ShowLauncher || m.gotoPicker.open || m.prompt.req != nil ||
		m.FilesViewPrompt() || m.RenameKind != RenameNone || m.filePrompt.Kind != filePromptNone ||
		m.ShowInbox && m.InboxReplyOpen() || m.review.open && m.ReviewEditing() ||
		w.InCopyMode() && w.CopyMode.State == terminal.CopyModeSearch
}

func (m *OS) tourLeave(final bool) tea.Cmd {
	t := &m.tour
	if t.at < 0 || t.at >= len(t.steps) {
		return nil
	}
	wait := t.steps[t.at].Wait
	if t.pin != "" && (final || wait == "tile") {
		if m.PiPWindowID() == t.pin {
			m.UnpinPiP()
		}
		t.pin = ""
	}
	var cmd tea.Cmd
	switch wait {
	case "context":
		if m.ContextMenu != nil {
			m.CloseContextMenu()
		}
	case "machine":
		if m.tourDid(wait) {
			m.CloseHostPicker()
		}
	case "picture", "markdown", "code":
		cmd = tourSet(m, "look", false)
	case "look", "scratch", "trip":
		cmd = tourSet(m, wait, false)
	}
	t.away = false
	return cmd
}

func (m *OS) tourRail(name string) image.Rectangle {
	r := m.helpRailBand()
	if r.Empty() {
		return r
	}
	edge := r.Max.X - 1
	if r.Min.X > 0 {
		edge = r.Min.X
	}
	if name == "rail-edge" {
		r.Min.X, r.Max.X = edge, edge+1
		return r
	}
	if r.Min.X > 0 {
		r.Min.X++
	} else {
		r.Max.X--
	}
	section := sidebarSectionSessions
	switch name {
	case "rail-files":
		section = sidebarSectionFiles
	case "rail-terminals":
		section = sidebarSectionTerminals
	case "rail-machine":
		var host image.Rectangle
		for _, h := range m.SidebarHits {
			if h.Kind == sidebarRowHost && h.SessionID != GlobalSessionName {
				host = image.Rect(r.Min.X, h.Y0, r.Max.X, h.Y1)
			}
			if h.Kind == sidebarRowHostSession {
				return host.Union(image.Rect(r.Min.X, h.Y0, r.Max.X, h.Y1))
			}
		}
		return host
	case "rail-row":
		row, ok := m.sidebarCursorRow()
		for _, h := range m.SidebarHits {
			if ok && sidebarNavRowsEqual(row, navRowOf(h)) {
				r.Min.Y, r.Max.Y = h.Y0, h.Y1
				return r
			}
		}
	}
	if y := m.sidebarSectionY[section]; name != "rail-header" && y[1] > y[0] {
		r.Min.Y, r.Max.Y = y[0], y[1]
	} else {
		r.Max.Y = r.Min.Y + 1
	}
	return r
}

func (m *OS) tourTarget(name string) (_ kcell.Rect, panel bool) {
	if m.tour.practice != nil {
		w, h := m.GetRenderWidth(), m.GetRenderHeight()
		x, y := (w-74)/2, (h-8)/2
		if w < 76 {
			x, y = (w-24)/2, 1
		}
		return kcell.Rect{X: x, Y: y, W: 24, H: 8}, true
	}
	var r image.Rectangle
	free := m.tour.view.Steps[m.tour.at].Wait || m.tour.steps[m.tour.at].Page == ""
	switch {
	case free && m.PrefixActive && !m.whichKeyRect.Empty():
		r = m.whichKeyRect
		panel = true
	case free && m.ContextMenu != nil:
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
	case strings.HasPrefix(name, "rail-"):
		r, panel = m.tourRail(name), true
	case strings.HasPrefix(name, "files-"):
		if m.explorer.open {
			sd := m.filesCur()
			if tab := m.filesTabCur(); tab.two && m.tour.steps[m.tour.at].Wait == "side" {
				dest := 1 - m.tour.mark.side
				if hit := m.explorer.segHits[dest]; hit.x1 > hit.x0 {
					r = image.Rect(hit.x0, m.explorer.tabsY, hit.x1, m.explorer.tabsY+1)
					panel = true
					break
				}
				sd = tab.sides[dest]
			}
			r = image.Rect(sd.box.x, sd.box.y, sd.box.x+sd.box.w, sd.box.y+sd.box.h)
			if name == "files-machine" {
				r.Max.Y = sd.crumbsY + 1
			}
			if name != "files-machine" && sd.rowsN > 0 && len(sd.rows) > 0 {
				r.Min.Y = sd.rowsTop + sd.cursor - sd.scroll
				r.Max.Y = r.Min.Y + 1
			}
			if b := m.explorer.lookBox; name == "files-look" && m.explorer.look && b.w > 0 {
				r = image.Rect(b.x, b.y, b.x+b.w, b.y+b.h)
			}
			if name == "files-machine" {
				r.Min.Y--
			} else {
				panel = true
			}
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
		r = image.Rect(left, top, left+m.GetContentWidth(), top+1)
		panel = true
	case name == "dock":
		r = m.helpDockBand()
		if m.Settings.DockbarPosition == "top" {
			r.Max.Y = min(r.Max.Y, r.Min.Y+1)
		} else {
			r.Min.Y = max(r.Min.Y, r.Max.Y-1)
		}
	case name == "pane", name == "title":
		w := m.GetFocusedWindow()
		if m.tour.pin != "" && m.tour.pin == m.PiPWindowID() {
			w = m.pipSource()
		}
		if w != nil {
			r, _, _ = m.helpPaneRects(w)
			left := m.GetLeftMargin()
			r = r.Intersect(image.Rect(left, r.Min.Y, left+m.GetContentWidth(), r.Max.Y))
		}
	case name == "menu":
		r = m.whichKeyRect
	case name == "workspaces":
		components := m.buildHelpComponents()
		for i := range components {
			if components[i].id == "dock/workspaces" {
				r = components[i].rect
				break
			}
		}
	}
	width, height := m.GetRenderWidth(), m.GetRenderHeight()
	r = r.Intersect(image.Rect(0, 0, width, height))
	if !r.Empty() && name != "pane" && name != "title" && name != "menu" && r.Dy() > height-12 && max(r.Min.X, width-r.Max.X) < 52 {
		r.Max.Y = min(r.Max.Y, r.Min.Y+max(1, height/3))
		panel = true
	}
	return kcell.Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()}, panel
}

func tourFileKind(name string) string {
	if isMarkdownName(name) {
		return "markdown"
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return "picture"
	case ".go", ".py", ".js", ".ts", ".rs", ".c", ".cpp", ".java", ".rb", ".sh":
		return "code"
	}
	return ""
}

func (m *OS) tourAvailable(wait string) bool {
	switch wait {
	case "picture", "markdown", "code":
		if !m.explorer.open {
			return false
		}
		sd := m.filesCur()
		for _, i := range sd.rows {
			if en := sd.Entries[i]; !en.Dir && tourFileKind(en.Name) == wait {
				return true
			}
		}
		return false
	case "side":
		return m.explorer.open && m.filesTabCur().two
	case "row":
		for i, row := range m.SidebarNav {
			if i != m.SidebarCursor && sidebarRowHasMenu(row) {
				return true
			}
		}
		return false
	}
	return true
}

func (m *OS) tourEnter() tea.Cmd {
	t := &m.tour
	if t.at == t.view.At {
		return nil
	}
	left := m.tourLeave(false)
	for i := t.view.At; i < len(t.steps)-1 && !m.tourAvailable(t.steps[i].Wait); {
		t.steps = slices.Delete(t.steps, i, i+1)
		t.view.Steps = slices.Delete(t.view.Steps, i, i+1)
	}
	t.at, t.moving, t.typed = t.view.At, true, false
	cmd := left
	if t.practice == nil {
		cmd = batchCmds(left, m.tourPage(t.steps[t.at].Page))
	}
	t.mark = m.tourMark()
	m.tourWords()
	v := &t.view.Steps[t.at]
	v.Wait = t.steps[t.at].Wait != ""
	if v.Wait && !v.Required {
		v.Try = tourButtonName(t.steps[t.at])
	}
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
	t.practice.Close()
	cmds := []tea.Cmd{m.tourLeave(true)}
	if m.ContextMenu != nil && !t.base[slices.Index(tourPages[:], "menu")] {
		m.CloseContextMenu()
	}
	for i, p := range tourPages {
		if m.tourShown(p) != t.base[i] {
			cmds = append(cmds, tourSet(m, p, t.base[i]))
		}
	}
	if t.def.ID == "folders" {
		if m.explorer.open && m.filesCur().hidden != t.hidden {
			m.FilesToggleHidden()
		}
		m.explorer.hidden = t.hidden
	}
	if t.def.ID == "sidebar" {
		if t.shown != m.Settings.SidebarEnabled {
			m.ToggleSidebar()
		}
		if t.widthPref != m.SidebarWidthPref || t.collapsed != m.SidebarCollapsed {
			m.SidebarWidthPref, m.SidebarCollapsed = t.widthPref, t.collapsed
			if m.AutoTiling {
				m.TileAllWindows()
			} else {
				m.ClampWindowsToView()
			}
			m.saveSidebarState()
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
	if s.Wait == "select" || s.Wait == "search" {
		v.Try = tourButtonName(*s)
		if w := m.GetFocusedWindow(); w.InCopyMode() {
			if w.CopyMode.State.InVisual() {
				v.Try = "Copy"
			}
			if w.CopyMode.State == terminal.CopyModeSearch {
				v.Try = "Find"
			}
		}
	}
	r, panel := m.tourTarget(s.Target)
	t.moving = t.moving || r != v.Target || panel != v.Panel
	v.Target, v.Panel = r, panel
}

func (t *tourState) drawPractice(f *ui.Frame) {
	r := t.view.Steps[t.at].Target
	prev := kit.Card(f, r, token.Overlay)
	x, y := r.X+2, r.Y+1
	f.Text(x, y, "Practice sessions", f.Style(ui.TextStrong, 0), 20)
	y += 2
	lit := f.Style(ui.TextStrong, token.Selected|token.Focused)
	if len(t.rows) == 0 {
		f.Text(x, y, "No sessions", lit, 20)
	}
	for i := range t.rows {
		row := &t.rows[i]
		ink := f.Style(ui.TextInk, 0)
		if !t.view.Waits() && i == len(t.rows)-1 {
			ink = lit
			f.Fill(kcell.Rect{X: x - 1, Y: y, W: 22, H: 1}, ink)
		}
		if row.Attached {
			f.Set(x, y, '●', ink)
		}
		f.Text(x+2, y, row.Name, ink, 15)
		f.TextR(x+20, y, strconv.Itoa(row.WindowCount), ink)
		y++
		for j := range row.Windows {
			f.Text(x+4, y, row.Windows[j].Title, f.Style(ui.TextMuted, 0), 16)
			y++
		}
	}
	f.Restore(prev)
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
		name := t.steps[t.at].Target
		v.Target, v.Panel = m.tourTarget(name)
		if name == "pane" || name == "title" {
			v.Focus = kcell.Rect{}
			if w := m.GetFocusedWindow(); w != nil {
				if w.InCopyMode() {
					x, y, ok := paneCursor(w)
					if ok {
						v.Focus = kcell.Rect{X: x, Y: y, W: 1, H: 1}
					}
				} else if m.Settings.WindowTitlePosition == "bottom" {
					v.Focus = v.Target
					v.Focus.Y += v.Focus.H - 1
					v.Focus.H = 1
				}
			}
		}
	}
	f.Begin(now)
	if t.practice != nil {
		f.FillSlot(f.Rect(), ui.Surface, 0)
	}
	t.view.Draw(f, kcell.Rect{W: c.W, H: c.H})
	if t.practice != nil && t.view.IsOpen() {
		t.drawPractice(f)
	}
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
	if !m.TourOpen() {
		return nil, false
	}
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "esc" {
		return m.endTour(), true
	}
	t := &m.tour
	if !m.tourShows() {
		return nil, t.practice != nil
	}
	if t.practice != nil {
		var act ui.Action
		switch k := msg.(type) {
		case tea.KeyPressMsg:
			act = t.view.Update(ui.Event{Kind: ui.KeyEvent, Key: k.String()})
		case tea.MouseClickMsg:
			if k.Button == tea.MouseLeft {
				act = t.view.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: k.X, Y: k.Y, Button: ui.Left, Action: ui.Press}})
			}
		case tea.MouseReleaseMsg, tea.MouseMotionMsg, tea.MouseWheelMsg, tea.PasteMsg:
			return nil, true
		default:
			return nil, false
		}
		switch act.Kind {
		case ui.Dismiss:
			return m.endTour(), true
		case ui.Activate:
			if t.view.Waits() {
				if err := t.practice.Do(t.steps[t.at].Wait); err != nil {
					m.ShowNotification(err.Error(), "error", m.Settings.NotificationDuration)
					return m.endTour(), true
				}
				t.rows = t.practice.Sessions()
				m.syncTour()
			}
		}
		return nil, true
	}
	waits := t.view.Waits()
	desk := t.steps[t.at].Page == ""
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.PrefixActive {
			if !waits || msg.String() != "enter" {
				return nil, false
			}
			m.SetMenuState(MenuState{})
		}
		if t.steps[t.at].Page == "copy" && m.tourShown("copy") && (msg.Code == tea.KeyLeft || msg.Code == tea.KeyRight) {
			return nil, false
		}
		if m.explorer.look && m.QuickLookOpen() && m.KeybindRegistry != nil && m.KeybindRegistry.Action(config.TableQuickLook, msg.String()) == "go_inside" {
			return nil, false
		}
		if waits && t.steps[t.at].Wait == "side" && m.KeybindRegistry != nil && m.KeybindRegistry.Action(config.TableFiles, msg.String()) == config.ActionFilesOtherSide {
			return nil, false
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
		if !taken && desk && !m.SidebarFocused && m.Mode == TerminalMode && msg.Text != "" {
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
	if act.Kind == ui.Activate && act.Text != "" && t.view.Steps[t.at].Try == act.Text {
		if t.view.Waits() {
			return m.tourClick(), true
		}
		return nil, true
	}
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
	if t := &m.tour; !t.view.Waits() && t.at == len(t.steps)-1 && t.steps[t.at].Page == "" {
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
		list = append([]*tour.Tour{t}, list...)
	}
	for i, t := range list {
		prefix := tourPalettePrefix
		if t.Advanced() {
			prefix = "Advanced tour: "
		}
		out = append(out, CommandPaletteItem{
			tour:     i + 1,
			Name:     prefix + strings.ToLower(t.Title[:1]) + t.Title[1:],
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
				id = "sidebar"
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
