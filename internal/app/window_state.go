package app

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const (
	takenRowsWait  = time.Second
	takenRailWait  = 300 * time.Millisecond
	takenCheckTick = 50 * time.Millisecond
)

type windowState struct {
	Opening    map[string][][]byte               `json:"opening,omitempty"`
	Caps       *HostCapabilities                 `json:"caps,omitempty"`
	HostReturn string                            `json:"host_return,omitempty"`
	LastHost   string                            `json:"last_host,omitempty"`
	LastName   string                            `json:"last_name,omitempty"`
	Panes      map[string]paneScroll             `json:"panes,omitempty"`
	Locations  map[string]*terminal.CopyLocation `json:"locations,omitempty"`
	Marks      map[string]paneMarks              `json:"marks,omitempty"`
	Manage     bool                              `json:"manage,omitempty"`
	Multi      []string                          `json:"multi,omitempty"`
	RailScroll []int                             `json:"rail_scroll,omitempty"`
	RailFocus  bool                              `json:"rail_focus,omitempty"`
	RailCursor int                               `json:"rail_cursor,omitempty"`
	Drafts     []draftState                      `json:"drafts,omitempty"`
	Bulk       *draftState                       `json:"bulk,omitempty"`
	Agents     *agentsState                      `json:"agents,omitempty"`
	Reply      *draftState                       `json:"reply,omitempty"`
	Target     *inputTarget                      `json:"target,omitempty"`
	Unsent     *unsentState                      `json:"unsent,omitempty"`
}

type paneMarks map[rune]terminal.Position

type paneScroll struct {
	Offset  int  `json:"offset"`
	Implied bool `json:"implied,omitempty"`
	X       int  `json:"x"`
	Y       int  `json:"y"`
}

type draftState struct {
	Edit         string          `json:"edit,omitempty"`
	EditOriginal string          `json:"edit_original,omitempty"`
	Session      string          `json:"session"`
	Window       string          `json:"window"`
	Host         string          `json:"host,omitempty"`
	Who          string          `json:"who,omitempty"`
	Context      string          `json:"context,omitempty"`
	CloseAfter   bool            `json:"close_after,omitempty"`
	Targets      [][3]string     `json:"targets,omitempty"`
	Parts        []composer.Part `json:"parts"`
	Cursor       int             `json:"cursor"`
	Automated    bool            `json:"automated,omitempty"`
}

type agentsState struct {
	Key        string         `json:"key"`
	Agent      string         `json:"agent"`
	Scroll     int            `json:"scroll"`
	Follow     bool           `json:"follow"`
	Region     ckRegion       `json:"region"`
	Tab        string         `json:"tab,omitempty"`
	Zoom       bool           `json:"zoom,omitempty"`
	SideHidden bool           `json:"side_hidden,omitempty"`
	Board      bool           `json:"board,omitempty"`
	BoardList  bool           `json:"board_list,omitempty"`
	Map        bool           `json:"map,omitempty"`
	MapLayout  string         `json:"map_layout,omitempty"`
	NeedsOnly  bool           `json:"needs_only,omitempty"`
	Folded     [ckGroups]bool `json:"folded"`
	Opened     [ckGroups]bool `json:"opened"`
	FoldSet    [ckGroups]bool `json:"fold_set"`
	Filter     string         `json:"filter,omitempty"`
	Query      string         `json:"query,omitempty"`
	Sort       int            `json:"sort,omitempty"`
}

type takenWindow struct {
	agents *agentsState
	reply  *draftState
	until  time.Time
	rail   time.Time
	done   bool
}

type takenTickMsg struct{}

// WindowState is what this window holds that no daemon keeps, for the build
// that replaces it. See OSOptions.WindowState.
func (m *OS) WindowState() json.RawMessage {
	multi := make([]string, 0, len(m.MultifocusSet))
	for k := range m.MultifocusSet {
		multi = append(multi, k)
	}
	slices.Sort(multi)
	st := windowState{
		Caps: m.hostCaps(), HostReturn: m.hostReturn, LastHost: m.lastSession.host, LastName: m.lastSession.name,
		Panes: m.paneScrolls(), Manage: m.chosenMode() == WindowManagementMode && len(m.Windows) > 0,
		Multi:      multi,
		RailScroll: m.SidebarScroll[:], RailFocus: m.SidebarFocused && !m.sidebarFocusSecondary, RailCursor: m.SidebarCursor,
	}
	at := m.inputTarget()
	if m.heldFor != nil {
		at = *m.heldFor
	}
	st.Target, st.Unsent = &at, m.unsent.state()
	st.Opening = m.pendingPaneInput()
	for _, w := range m.Windows {
		if loc := w.CopyLocation(); loc != nil {
			if st.Locations == nil {
				st.Locations = make(map[string]*terminal.CopyLocation)
			}
			st.Locations[w.ID] = loc
		}
		if w.CopyMode != nil && len(w.CopyMode.Marks) != 0 {
			if st.Marks == nil {
				st.Marks = make(map[string]paneMarks)
			}
			st.Marks[w.ID] = w.CopyMode.Marks
		}
	}
	r := &m.Inbox.reply
	for _, k := range r.draftOrder {
		at := strings.LastIndexByte(k, '/')
		if at < 0 || r.drafts[k] == nil {
			continue
		}
		d := draftOf(r.drafts[k])
		d.Session, d.Window = k[:at], k[at+1:]
		st.Drafts = append(st.Drafts, *d)
	}
	if r.bulkDraft != nil {
		st.Bulk = draftOf(r.bulkDraft)
	}
	if ed := r.editor; ed != nil && m.ShowInbox {
		d := draftOf(ed.comp)
		d.Edit, d.EditOriginal = ed.edit, ed.editOriginal
		d.Session, d.Window, d.Host, d.Who, d.Context, d.CloseAfter = ed.session, ed.window, ed.host, ed.who, ed.context, ed.closeAfter
		for _, t := range ed.targets {
			d.Targets = append(d.Targets, [3]string{t.session, t.window, t.who})
		}
		st.Reply = d
	}
	if t := m.taken; t != nil && !t.done && t.agents != nil && m.ShowInbox && st.Reply == nil {
		st.Agents, st.Reply = t.agents, t.reply
	} else if m.ShowInbox {
		ck := &m.Inbox.ck
		st.Agents = &agentsState{
			Key: ck.key, Agent: ck.akey, Scroll: ck.scroll, Follow: ck.follow, Region: ck.region, Tab: ck.tab, Zoom: ck.zoom,
			SideHidden: ck.sideHidden, Board: ck.board, Map: ck.mp.on, MapLayout: ck.mp.layout, BoardList: ck.boardList, NeedsOnly: ck.needsOnly,
			Folded: ck.folded, Opened: ck.opened, FoldSet: ck.foldSet,
			Filter: m.Inbox.Filter, Query: m.Inbox.agents.query, Sort: m.Inbox.agents.sort,
		}
	}
	data, err := jsonx.Marshal(st)
	if err != nil {
		m.LogError("The state of this window could not be written: %v", err)
		return nil
	}
	return data
}

func draftOf(c *composer.Model) *draftState {
	return &draftState{Parts: c.Parts(), Cursor: c.Cursor(), Automated: c.Automated()}
}

func (d *draftState) load(c *composer.Model) {
	c.Load(d.Parts, d.Cursor)
	if d.Automated {
		c.MarkAutomated()
	}
}

func (m *OS) replyComposer(placeholder string, sendNow bool) *composer.Model {
	return composer.New(composer.Options{
		MaxRows: m.composerRows(inboxReplyRows), Placeholder: placeholder, Images: true, SendNow: sendNow,
		ListKey: m.composerListKey, ListKeyHint: m.composerListKeyHint,
	})
}

// WindowStateCaps is the terminal's capabilities in a WindowState, nil when it
// has none. The process that takes the terminal over does not ask for them
// again, because the person may already type on it.
func WindowStateCaps(raw json.RawMessage) *HostCapabilities {
	var st windowState
	if len(raw) == 0 || jsonx.Unmarshal(raw, &st) != nil {
		return nil
	}
	return st.Caps
}

// TakeWindowState puts back what WindowState read in the process before this
// one. Call it once the session is restored.
func (m *OS) TakeWindowState(raw json.RawMessage) {
	var st windowState
	if len(raw) == 0 || jsonx.Unmarshal(raw, &st) != nil {
		return
	}
	if m.AttachedHost != "" {
		m.hostReturn = st.HostReturn
	}
	if st.LastName != "" {
		m.lastSession = lastSession{host: st.LastHost, name: st.LastName}
	}
	m.heldFor = st.Target
	if st.Unsent != nil {
		m.unsent.put(st.Unsent)
	}
	if !m.notDrawn {
		m.sendUnsent()
	}
	m.resumePaneInput(st.Opening)
	m.putPaneScrolls(st.Panes)
	for id, marks := range st.Marks {
		if w := m.windowByID(id); w != nil {
			if w.CopyMode == nil {
				w.CopyMode = &terminal.CopyMode{}
			}
			w.CopyMode.Marks = marks
		}
	}
	for id, loc := range st.Locations {
		if w := m.windowByID(id); w != nil {
			w.RestoreCopyLocation(loc)
		}
	}
	if st.Manage {
		m.ChooseMode(WindowManagementMode, ModeCauseRestore)
	}
	for _, id := range st.Multi {
		if m.windowByID(id) != nil {
			if m.MultifocusSet == nil {
				m.MultifocusSet = make(map[string]bool)
			}
			m.MultifocusSet[id] = true
		}
	}
	copy(m.SidebarScroll[:], st.RailScroll)
	if st.RailFocus {
		m.EnterSidebarFocus()
		m.SidebarCursor = st.RailCursor
	}
	for i := range st.Drafts {
		d := &st.Drafts[i]
		c := m.replyComposer("Type your reply.", true)
		d.load(c)
		m.keepInboxDraft(d.Session, d.Window, c)
	}
	if st.Bulk != nil {
		m.Inbox.reply.bulkDraft = m.replyComposer("Type the reply to send to each.", false)
		st.Bulk.load(m.Inbox.reply.bulkDraft)
	}
	now := time.Now()
	m.taken = &takenWindow{agents: st.Agents, reply: st.Reply, rail: now.Add(takenRailWait), until: now.Add(takenRailWait)}
	if st.Agents != nil {
		m.taken.until = now.Add(takenRowsWait)
		m.openTakenAgents(st.Agents)
	}
}

func (m *OS) openTakenAgents(a *agentsState) {
	if !m.ShowInbox {
		m.openInbox(a.Filter, "", false)
		if !m.ShowInbox {
			return
		}
	}
	ck := &m.Inbox.ck
	m.Inbox.agents.query, m.Inbox.agents.sort = a.Query, a.Sort
	ck.sideHidden, ck.board, ck.boardList, ck.needsOnly = a.SideHidden, a.Board, a.BoardList, a.NeedsOnly
	ck.mp.on, ck.mp.layout = a.Map && !a.Board, a.MapLayout
	ck.folded, ck.opened, ck.foldSet = a.Folded, a.Opened, a.FoldSet
	ck.region, ck.zoom, ck.tab = a.Region, a.Zoom, a.Tab
	m.cockpitTouchRows()
	m.cockpitRows()
	ck.key, ck.akey, ck.scroll, ck.follow = a.Key, a.Agent, a.Scroll, a.Follow
	m.cockpitClamp()
	m.cockpitSync()
	ck.scroll, ck.follow, ck.tab = a.Scroll, a.Follow, a.Tab
	m.cockpitTouch()
}

func (m *OS) openTakenReply(d *draftState) {
	if len(d.Targets) > 0 {
		comp := m.replyComposer("Type the reply to send to each.", false)
		d.load(comp)
		m.Inbox.reply.bulkDraft = comp
		targets := make([]replyTarget, 0, len(d.Targets))
		for _, t := range d.Targets {
			targets = append(targets, replyTarget{session: t[0], window: t[1], who: t[2]})
		}
		m.openBulkReply(targets)
		return
	}
	var opened bool
	if d.Host != "" {
		opened = m.openHostReply(d.Host, d.Session, d.Window, d.Who, d.Context)
	} else {
		opened = m.openInboxReply(d.Session, d.Window, d.Who, d.Context, d.CloseAfter)
	}
	if !opened {
		comp := m.replyComposer("Type your reply.", true)
		d.load(comp)
		m.keepInboxDraft(d.Session, d.Window, comp)
		return
	}
	ed := m.Inbox.reply.editor
	d.load(ed.comp)
	ed.edit, ed.editOriginal = d.Edit, d.EditOriginal
	ed.who = d.Who
}

func (m *OS) railLoaded() bool { return m.GetSidebarWidth() == 0 || m.federationLoaded() }

func (m *OS) takenReady(now time.Time) bool {
	t := m.taken
	if !now.Before(t.until) {
		return true
	}
	if !m.railLoaded() && now.Before(t.rail) {
		return false
	}
	if t.agents == nil {
		return true
	}
	if !m.Inbox.Live {
		return false
	}
	if t.agents.Agent == "" {
		return true
	}
	for _, e := range m.inboxAgentsList() {
		if agentKey(e) == t.agents.Agent {
			return true
		}
	}
	return false
}

func (m *OS) takenThreadRead() bool {
	if !m.threadShown() {
		return true
	}
	e, ok := m.cockpitAgent()
	if !ok {
		return true
	}
	t := m.Inbox.threads.byKey[agentKey(e)]
	return t != nil && (t.read || !t.loading)
}

func (m *OS) stepTaken() tea.Cmd {
	t := m.taken
	now := time.Now()
	if t == nil || (!t.done && !m.takenReady(now)) {
		return nil
	}
	var fetch tea.Cmd
	if !t.done {
		t.done = true
		if t.agents != nil && m.ShowInbox {
			m.openTakenAgents(t.agents)
			if t.reply != nil {
				m.openTakenReply(t.reply)
			}
		}
		m.releaseHeldInput()
		fetch = tea.Batch(m.InboxApprovalFetch(), m.InboxQuestionFetch(), m.InboxRecapFetch(), m.InboxAgentsTick(),
			m.InboxThreadFetch(), m.CockpitSideFetch())
	}
	if now.Before(t.until) && !m.takenThreadRead() {
		return fetch
	}
	m.taken = nil
	m.MarkAllDirty()
	m.renderSkipped = false
	return tea.Batch(fetch, m.RequestFlush())
}

// StartWindowInput takes a paused reader. Queued keys stay in the terminal
// until WindowDrawn, and until stepTaken opens the reply editor.
func (m *OS) StartWindowInput(in HostInput) {
	m.UseHostInput(in)
	if m.notDrawn || (m.taken != nil && m.taken.agents != nil) {
		m.inputHeld = true
		return
	}
	m.routeHeldInput()
	in.Resume()
}

func (m *OS) takenTick() tea.Cmd {
	if m.taken == nil {
		return nil
	}
	return m.tickUntilStop(takenCheckTick, func(time.Time) tea.Msg { return takenTickMsg{} })
}

func (m *OS) paneScrolls() map[string]paneScroll {
	var out map[string]paneScroll
	for _, w := range m.Windows {
		if !w.InCopyMode() {
			continue
		}
		if out == nil {
			out = make(map[string]paneScroll)
		}
		cm := w.CopyMode
		out[w.ID] = paneScroll{Offset: w.ScrollbackOffset, Implied: cm.Implicit, X: cm.CursorX, Y: cm.CursorY}
	}
	return out
}

func (m *OS) putPaneScrolls(views map[string]paneScroll) {
	for id, v := range views {
		w := m.windowByID(id)
		if w == nil || w.InCopyMode() {
			continue
		}
		if v.Implied {
			w.EnterCopyModeImplicit()
		} else {
			w.EnterCopyMode()
		}
		w.CopyMode.CursorX = min(max(v.X, 0), max(w.ContentWidth()-1, 0))
		w.CopyMode.CursorY = min(max(v.Y, 0), max(w.ContentHeight()-1, 0))
		w.CopyMode.ScrollOffset = v.Offset
		w.ScrollbackOffset = v.Offset
		w.RecordScrollAnchor()
		w.InvalidateCache()
		w.MarkContentDirty()
	}
}

func (m *OS) copyModes() map[string]terminal.CopyView {
	out := make(map[string]terminal.CopyView)
	for _, w := range m.Windows {
		if w != nil && w.CopyMode != nil && (w.InCopyMode() || len(w.CopyMode.Marks) > 0) {
			out[w.ID] = w.CopyView()
		}
	}
	return out
}

func (m *OS) putCopyModes(kept map[string]terminal.CopyView) {
	for id, k := range kept {
		w := m.windowByID(id)
		if w == nil {
			continue
		}
		if w.CopyMode == nil {
			w.CopyMode = &terminal.CopyMode{}
		}
		w.RestoreCopyView(k)
	}
}
