package app

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const (
	navActionGo     = "navigator_go"
	navActionRename = "navigator_rename"
	navActionMark   = "navigator_mark"
	navActionMove   = "navigator_move"
	navActionClose  = "navigator_close"
)

const navigatorMenuKey = "."

const navCloseTimeout = 30 * time.Second

func (m *OS) navigatorTarget() (navRow, *navSession, bool) {
	rows := m.navigatorRows()
	i := m.navigator.list.Cursor
	if i < 0 || i >= len(rows) {
		return navRow{}, nil, false
	}
	return rows[i], &m.navigator.sessions[rows[i].Session], true
}

func (m *OS) navOnAttachedMachine(s *navSession) bool {
	return s.Host == "" || s.Host == m.attachedMachine()
}

func (m *OS) navigatorCovered() bool {
	stack := m.OverlayStack()
	return m.Renaming() || m.ContextMenuActive() || len(stack) == 0 || stack[len(stack)-1] != "navigator"
}

func (m *OS) navigatorCanChange(s *navSession) bool {
	why := ""
	switch {
	case s.Note != "":
		why = "The navigator could not read that session. Close the navigator and open it again."
	case !s.Current && m.DaemonClient == nil:
		why = "This client has no daemon. It cannot change another session."
	default:
		return true
	}
	m.ShowNotification(why, "info", m.Settings.NotificationDuration)
	return false
}

// NavigatorOpenMenu opens the menu of the row under the cursor, below that
// row. Every row of it runs on that session, workspace or pane.
func (m *OS) NavigatorOpenMenu() {
	m.navigatorMenuAt(m.GetRenderWidth()/2, m.GetRenderHeight()/2)
	if m.ContextMenuActive() {
		m.ContextMenu.navBelowRow = true
		m.anchorNavigatorMenu(m.ContextMenu)
	}
}

func (m *OS) anchorNavigatorMenu(cm *ContextMenu) {
	h, ok := m.overlayHitByKind("navigator")
	if !cm.navBelowRow || !ok {
		return
	}
	for _, r := range h.Rows {
		if r.Idx == m.navigator.list.Cursor {
			cm.AnchorX, cm.AnchorY = h.OriginX+r.Rect.X0+4, h.OriginY+r.Rect.Y1
			return
		}
	}
}

func (m *OS) navigatorMenuAt(x, y int) {
	r, s, ok := m.navigatorTarget()
	if !ok {
		return
	}
	row := func(icon, label, action, key string) ContextMenuItem {
		return ContextMenuItem{Icon: icon, Label: label, Action: action, Hint: key}
	}
	cm := &ContextMenu{Target: CtxTargetNavigator, WindowIndex: -1, AnchorX: x, AnchorY: y, navKey: m.navRowKey(r)}
	what := "session"
	switch r.Kind {
	case navRowPane:
		cm.Title, what = s.paneName(&s.Panes[r.Pane]), "window"
	case navRowWorkspace:
		what = m.workspaceWord()
		cm.Title = m.WorkspaceWordTitle() + " " + m.navWorkspaceName(s, r.Workspace)
	default:
		cm.Title = s.label()
	}
	cm.Items = []ContextMenuItem{
		row(glyphSwitch, "Go to", navActionGo, overlay.EnterKey()),
		separator(),
		row(glyphRename, "Rename", navActionRename, "r"),
	}
	switch {
	case r.Kind != navRowSession:
		label := "Mark to move"
		if m.navMarkedRow(r) {
			label = "Take the mark off"
		}
		cm.Items = append(cm.Items, row(glyphCut, label, navActionMark, "m"))
	case m.navOnAttachedMachine(s) && m.DaemonClient != nil:
		cm.SessionID = s.Name
		cm.Items = append(cm.Items,
			row(glyphColor, "Session color", "set_session_accent", ""),
			row(glyphRename, "Note...", "set_note", ""))
	}
	if m.navigator.mark != nil {
		cm.Items = append(cm.Items, row(glyphPaste, "Move the marked row here", navActionMove, "p"))
	}
	label := "Close " + what
	if r.Kind == navRowSession {
		label = "Kill session"
	}
	closing := row(glyphClose, label, navActionClose, "x")
	closing.Warn = true
	cm.Items = append(cm.Items, separator(), closing)
	cm.home()
	m.ContextMenu = cm
}

// ContextMenuKeyAction is the action of the navigator menu's row that names
// key, or "" when the open menu is another one or has no such row.
func (m *OS) ContextMenuKeyAction(key string) string {
	cm := m.ContextMenu
	if cm == nil || cm.Target != CtxTargetNavigator {
		return ""
	}
	for _, it := range cm.Items {
		if it.Hint == key && !it.Dim && !it.Sep {
			m.carryMenuTarget(cm)
			return it.Action
		}
	}
	return ""
}

// NavigatorRunMenu runs a row of the navigator's menu. handled is false for
// an action that is not one of the navigator's own.
func (m *OS) NavigatorRunMenu(action string) (cmd tea.Cmd, handled bool) {
	switch action {
	case navActionGo, navActionRename, navActionMark, navActionMove, navActionClose:
		if m.menuFrom != nil && !m.navigatorHasKey(m.menuFrom.navKey) {
			m.noteNavigatorRowGone()
			return nil, true
		}
		if m.menuFrom != nil {
			m.navigatorSelectKey(m.menuFrom.navKey)
		}
	}
	switch action {
	case navActionGo:
		m.NavigatorActivateSelected()
		return m.TakeSidebarCmd(), true
	case navActionRename:
		m.NavigatorRenameSelected()
	case navActionMark:
		m.NavigatorMark()
	case navActionMove:
		return m.NavigatorMoveMarked(), true
	case navActionClose:
		return m.NavigatorCloseSelected(), true
	default:
		return nil, false
	}
	return nil, true
}

// NavigatorRenameSelected opens the rename editor on the session, workspace
// or pane under the cursor. The navigator stays open below it.
func (m *OS) NavigatorRenameSelected() {
	r, s, ok := m.navigatorTarget()
	if !ok || !m.navigatorCanChange(s) {
		return
	}
	switch r.Kind {
	case navRowSession:
		m.BeginRenameSessionOn(m.itemMachine(s.Host), s.Name, s.label())
	case navRowWorkspace:
		m.BeginRenameWorkspace(r.Workspace)
		if !s.Current {
			m.renameIn(s, s.WorkspaceNames[r.Workspace])
		}
	case navRowPane:
		p := &s.Panes[r.Pane]
		if s.Current {
			if i := m.windowIndexByID(p.ID); i >= 0 {
				m.BeginRenameWindow(m.Windows[i])
			}
			return
		}
		name := p.Name
		if isDefaultTitle(name, p.ID) {
			name = ""
		}
		m.RenameKind, m.RenameTargetID = RenameWindow, p.ID
		m.renameIn(s, name)
	}
}

func (m *OS) renameIn(s *navSession, seed string) {
	m.renameSession, m.renameSessionLabel = s.Name, s.label()
	m.renameMachine, m.renameSeed = m.itemMachine(s.Host), seed
	m.rename.Set(seed)
}

type closeElsewhere struct {
	label, question, line string
	toll                  sessionToll
	run                   func() tea.Cmd
}

// NavigatorCloseSelected asks to close the row under the cursor: a session, a
// workspace or a pane, in any session the navigator lists. It opens the close
// dialog, which counts what the close takes down and asks first, as the
// rail's close does. The navigator stays open below the dialog, so a cancel
// and a close both come back to it.
func (m *OS) NavigatorCloseSelected() tea.Cmd {
	r, s, ok := m.navigatorTarget()
	if !ok || !m.navigatorCanChange(s) {
		return nil
	}
	switch {
	case r.Kind == navRowSession && s.Current:
		return m.OpenSessionClose()
	case r.Kind == navRowSession && m.navOnAttachedMachine(s):
		return m.OpenSessionCloseFor(s.Name)
	case r.Kind == navRowSession && m.navigator.loading:
		m.ShowNotification("The navigator is reading the panes. Wait for the list and try again.", "info", m.Settings.NotificationDuration)
		return nil
	case r.Kind == navRowWorkspace && s.Current:
		if len(m.workspacePanes(r.Workspace)) == 0 {
			return nil
		}
		m.SessionCloseWorkspace = r.Workspace
		return m.OpenSessionClose()
	case r.Kind == navRowPane && s.Current:
		m.OpenSessionCloseForWindow(m.windowIndexByID(s.Panes[r.Pane].ID))
		return nil
	}
	if r.Kind == navRowSession && s.SessionID == "" {
		m.ShowNotification("The session ID is missing. Reopen the navigator and try again.", "error", m.Settings.NotificationDuration)
		return nil
	}
	m.openCloseElsewhere(m.navigatorClosePlan(r, s))
	return nil
}

func (m *OS) navigatorClosePlan(r navRow, s *navSession) *closeElsewhere {
	in := s.label()
	if !m.navOnAttachedMachine(s) {
		in += " on " + printableTitle(s.Host)
	}
	c := &closeElsewhere{}
	count := func(p *navPane) {
		c.toll.Panes++
		c.toll.count(p.AgentState)
	}
	params, expect := map[string]any{"session": s.Name}, map[string]any(nil)
	verb, done, who := "", "", ""
	switch r.Kind {
	case navRowPane:
		p := &s.Panes[r.Pane]
		name := s.paneName(p)
		count(p)
		if c.toll.Working == 0 && c.toll.Blocked == 0 {
			c.line = "Only its shell runs in " + name + "."
			if p.Command != "" || p.Harness != "" {
				c.line = name + " is running " + navPaneCommand(s, p) + "."
			}
		}
		c.label = "Close window"
		c.question = "Close window '" + name + "' in " + in + "?"
		verb, params["window"], done = "close-window", p.ID, "Closed "+name+" in "+in+"."
		expect, who = sawAgent(p.Harness), name
		if p.Harness != "" && (p.AgentState == "idle" || p.AgentState == "done") {
			expect["at_rest"] = true
		}
	case navRowWorkspace:
		for i := range s.Panes {
			if s.Panes[i].Workspace == r.Workspace {
				count(&s.Panes[i])
			}
		}
		ws := m.workspaceWord() + " " + m.navWorkspaceName(s, r.Workspace)
		c.label = "Close " + m.workspaceWord()
		c.question = "Close every pane on " + ws + " of " + in + "?"
		verb, params["workspace"], done = "close-workspace", r.Workspace, "Closed "+ws+" of "+in+"."
	default:
		for i := range s.Panes {
			count(&s.Panes[i])
		}
		c.toll.Scratch = s.Scratch
		c.toll.Panes += s.Scratch
		c.label = "Kill session"
		c.question = "Close " + in + "?"
		done = "Closed " + in + "."
	}
	machine, name, kind, attached := m.itemMachine(s.Host), s.Name, r.Kind, m.navOnAttachedMachine(s)
	id := s.SessionID
	c.run = func() tea.Cmd {
		call, client := m.machineCaller(machine), m.DaemonClient
		return func() tea.Msg {
			var err error
			if kind == navRowSession {
				err = closeNamedSession(call, name, id, navCloseTimeout)
			} else {
				_, err = callExpecting(call, verb, params, expect, navCloseTimeout)
			}
			if why := paneChanged(who, err); why != "" {
				err = errors.New(why + " Look at it, then close it again")
			}
			if refusal := linkRefusal(machine, err); refusal != "" {
				err = errors.New(refusal)
			}
			if err == nil && attached && client != nil {
				client.TryRefreshSessionList()
			}
			msg := navigatorClosedMsg{Done: done, Err: err}
			if kind == navRowSession {
				msg.Host, msg.Session = machine, name
			}
			return msg
		}
	}
	return c
}

func (m *OS) openCloseElsewhere(c *closeElsewhere) {
	m.CloseSessionClose()
	m.closeElsewhere = c
	m.closeList = listnav.State{Cursor: SessionCloseRowCancel}
	m.ShowSessionClose = true
}

type navigatorClosedMsg struct {
	Done          string
	Err           error
	Host, Session string
}

func (m *OS) applyNavigatorClosed(msg navigatorClosedMsg) tea.Cmd {
	if msg.Err != nil {
		m.ShowNotification(fmt.Sprintf("Close failed: %v", msg.Err), "error", m.Settings.NotificationDuration*2)
		return m.navigatorReload()
	}
	m.ShowNotification(msg.Done, "success", m.Settings.NotificationDuration)
	if msg.Session != "" {
		m.editFederationSessions(msg.Host, func(l []FederationSession) []FederationSession {
			return sortx.DeleteFunc(l, func(s FederationSession) bool { return s.Name == msg.Session })
		})
	}
	return m.navigatorReload()
}

func (m *OS) editFederationSessions(host string, edit func([]FederationSession) []FederationSession) {
	i := -1
	for idx, h := range m.FederationHosts {
		if h.Name == host {
			i = idx
			break
		}
	}
	if i < 0 {
		return
	}
	hosts := slices.Clone(m.FederationHosts)
	hosts[i].Sessions = edit(slices.Clone(hosts[i].Sessions))
	m.FederationHosts = hosts
}

func (m *OS) navigatorReload() tea.Cmd {
	nav := &m.navigator
	if !nav.open || nav.moving {
		return nil
	}
	before, had := m.navigatorSelectedKey()
	fresh := m.navigatorSessions()
	for i := range fresh {
		if j := m.navSessionIndex(fresh[i].key()); j >= 0 && !fresh[i].Current {
			fresh[i].keepRead(&nav.sessions[j])
		}
	}
	nav.sessions = fresh
	if nav.cancel != nil {
		nav.cancel()
	}
	nav.gen++
	nav.loading = m.DaemonClient != nil
	m.navigatorRestore(before, had)
	m.MarkAllDirty()
	if m.DaemonClient == nil {
		return nil
	}
	return m.navigatorLoad()
}

func (s *navSession) keepRead(from *navSession) {
	if s.WorkspaceNames == nil {
		s.WorkspaceNames = from.WorkspaceNames
	}
	s.Shell, s.Bound, s.Shown = from.Shell, from.Bound, from.Shown
	if len(s.Panes) == 0 && s.Host != "" {
		s.Panes = from.Panes
		return
	}
	for i := range s.Panes {
		p := &s.Panes[i]
		j := -1
		for idx, c := range from.Panes {
			if c.ID == p.ID {
				j = idx
				break
			}
		}
		if j < 0 {
			continue
		}
		old := from.Panes[j]
		old.Name, old.Workspace = p.Name, p.Workspace
		old.AgentState, old.Harness, old.DoneSeen, old.Subagents = p.AgentState, p.Harness, p.DoneSeen, p.Subagents
		*p = old
	}
}

func (m *OS) navCurrentTitle(old string) string {
	if m.SessionDisplayName != "" {
		return m.SessionDisplayName
	}
	return old
}
