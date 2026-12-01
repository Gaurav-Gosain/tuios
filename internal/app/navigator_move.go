package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"image/color"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

const (
	navUndoDepth       = 20
	navDefaultCapacity = 9
)

type navMark struct {
	Session string
	Kind    navRowKind
	Pane    string
}

type navName struct {
	Session   string
	Workspace int
	Name      string
}

type navMove struct {
	Host        string
	FromSession string
	ToSession   string
	Windows     []string
	Workspace   int
	Return      int
	Beside      string
	Side        string
	Order       []int
	Names       []navName
	Restore     *navRestore
}

type navRestore struct {
	Workspace int
	Name      string
}

type navMoveResult struct {
	Moved []string
	Note  string
}

type navMover interface {
	Move(mv navMove) (navMoveResult, error)
}

type navVerbMover struct {
	call func(verb string, params map[string]any) (json.RawMessage, error)
}

func (c navVerbMover) Move(mv navMove) (navMoveResult, error) {
	var res navMoveResult
	if mv.Order != nil {
		_, err := c.call("set-workspace-order", map[string]any{"session": mv.FromSession, "order": mv.Order})
		return res, err
	}
	var order []int
	final := mv.Workspace
	if mv.Restore != nil {
		slot, ord, fin, err := c.restoreSlot(mv.ToSession, mv.Restore.Workspace)
		if err != nil {
			return res, err
		}
		mv.Workspace, order, final = slot, ord, fin
	}
	across := mv.FromSession != mv.ToSession
	for _, w := range mv.Windows {
		id, note, err := c.moveOne(mv, w, across)
		if err != nil {
			if across && len(res.Moved) > 0 {
				left, back := c.putBack(mv, res.Moved)
				res.Moved = left
				if back != nil {
					return res, errfmt.Errorf("%w (and %d moved panes could not be put back: %v)", err, len(left), back)
				}
				return res, errfmt.Errorf("%w (the panes already moved were put back)", err)
			}
			return res, err
		}
		res.Moved = append(res.Moved, id)
		if note != "" {
			res.Note = note
		}
	}
	if order != nil {
		if _, err := c.call("set-workspace-order", map[string]any{"session": mv.ToSession, "order": order}); err != nil {
			return res, errfmt.Errorf("the workspace did not return to its place: %w", err)
		}
	}
	names := mv.Names
	if mv.Restore != nil && mv.Restore.Name != "" {
		names = append(slices.Clone(names), navName{Session: mv.ToSession, Workspace: final, Name: mv.Restore.Name})
	}
	for _, n := range names {
		if _, err := c.call("set-workspace-name", map[string]any{"session": n.Session, "workspace": n.Workspace, "name": n.Name}); err != nil {
			return res, errfmt.Errorf("the workspace name did not follow: %w", err)
		}
	}
	return res, nil
}

func (c navVerbMover) restoreSlot(sess string, want int) (slot int, order []int, final int, err error) {
	raw, err := c.call("list-windows", map[string]any{"session": sess})
	if err != nil {
		return 0, nil, 0, err
	}
	var list struct {
		Windows []struct {
			Workspace int  `json:"workspace"`
			Scratch   bool `json:"scratch"`
		} `json:"windows"`
	}
	if err := jsonx.Unmarshal(raw, &list); err != nil {
		return 0, nil, 0, err
	}
	var used []int
	for _, w := range list.Windows {
		if !w.Scratch && !slices.Contains(used, w.Workspace) {
			used = append(used, w.Workspace)
		}
	}
	slices.Sort(used)
	if !slices.Contains(used, want) {
		return want, nil, want, nil
	}
	raw, err = c.call("session-info", map[string]any{"session": sess})
	if err != nil {
		return 0, nil, 0, err
	}
	var info struct {
		Bound int `json:"num_workspaces"`
	}
	_ = jsonx.Unmarshal(raw, &info)
	bound := info.Bound
	if bound <= 0 {
		bound = navDefaultCapacity
	}
	for ws := 1; ws <= bound; ws++ {
		if slices.Contains(used, ws) {
			continue
		}
		at := min(max(want-1, 0), len(used))
		order = slices.Insert(slices.Clone(used), at, ws)
		slots := slices.Sorted(slices.Values(order))
		return ws, order, slots[at], nil
	}
	return 0, nil, 0, errfmt.Errorf("session %s has no free workspace to put it back in", sess)
}

func (c navVerbMover) moveOne(mv navMove, w string, across bool) (id, note string, err error) {
	if mv.Beside != "" && !across {
		_, err := c.call("move-window", map[string]any{"session": mv.FromSession, "window": w, "beside": mv.Beside, "side": mv.Side})
		return w, "", err
	}
	params := map[string]any{"session": mv.FromSession, "window": w, "workspace": mv.Workspace}
	if across {
		params["to_session"] = mv.ToSession
	}
	raw, err := c.call("move-window", params)
	if err != nil {
		return w, "", err
	}
	id = w
	var out struct {
		ID string `json:"window_id"`
	}
	if jsonx.Unmarshal(raw, &out) == nil && out.ID != "" {
		id = out.ID
	}
	if mv.Beside != "" {
		if _, err := c.call("move-window", map[string]any{"session": mv.ToSession, "window": id, "beside": mv.Beside, "side": mv.Side}); err != nil {
			note = fmt.Sprintf("it is on the workspace but not beside the pane: %v", err)
		}
	}
	return id, note, nil
}

func (c navVerbMover) putBack(mv navMove, moved []string) (left []string, first error) {
	for _, id := range slices.Backward(moved) {
		_, err := c.call("move-window", map[string]any{"session": mv.ToSession, "window": id, "to_session": mv.FromSession, "workspace": mv.Return})
		if err != nil {
			left = append([]string{id}, left...)
			if first == nil {
				first = err
			}
		}
	}
	return left, first
}

type navDialMover struct {
	build string
}

func (d navDialMover) Move(mv navMove) (navMoveResult, error) {
	c, err := dialSessionDaemon(mv.Host, d.build)
	if err != nil {
		return navMoveResult{}, err
	}
	defer func() { _ = c.Close() }()
	return navVerbMover{call: func(verb string, params map[string]any) (json.RawMessage, error) {
		return c.Call(verb, params)
	}}.Move(mv)
}

func (m *OS) navMoverInUse() navMover {
	if m.navigator.mover == nil {
		build := ""
		if m.DaemonClient != nil {
			build = m.DaemonClient.ClientVersion()
		}
		m.navigator.mover = navDialMover{build: build}
	}
	return m.navigator.mover
}

type navPlace struct {
	session      string
	workspace    int
	above, below string
}

type navUndo struct {
	Label string
	Moves []navMove
}

type navPlan struct {
	Move    navMove
	Text    string
	Done    string
	Blocked string
	places  map[string]navPlace
	oldWS   []int
	srcName string
	emptied bool
}

func (s *navSession) capacity() int {
	if s.Bound > 0 {
		return s.Bound
	}
	return navDefaultCapacity
}

func (s *navSession) freeWorkspace() (int, bool) {
	used := s.workspaces()
	for ws := 1; ws <= s.capacity(); ws++ {
		if !slices.Contains(used, ws) {
			return ws, true
		}
	}
	return 0, false
}

func (s *navSession) shownWorkspace() int {
	if s.Shown > 0 {
		return s.Shown
	}
	if len(s.Panes) > 0 {
		return s.Panes[0].Workspace
	}
	return 1
}

func (s *navSession) placeOf(id string) navPlace {
	pl := navPlace{session: s.Name}
	i := slices.IndexFunc(s.Panes, func(p navPane) bool { return p.ID == id })
	if i < 0 {
		return pl
	}
	pl.workspace = s.Panes[i].Workspace
	for j := i - 1; j >= 0; j-- {
		if s.Panes[j].Workspace == pl.workspace {
			pl.above = s.Panes[j].ID
			break
		}
	}
	if pl.above == "" {
		for j := i + 1; j < len(s.Panes); j++ {
			if s.Panes[j].Workspace == pl.workspace {
				pl.below = s.Panes[j].ID
				break
			}
		}
	}
	return pl
}

func (s *navSession) label() string {
	if s.Title != "" {
		return printableTitle(s.Title)
	}
	return s.Name
}

func (s *navSession) paneName(p *navPane) string {
	name, _, _ := navPaneLabel(p)
	return name
}

func (m *OS) navSessionIndex(key string) int {
	return slices.IndexFunc(m.navigator.sessions, func(s navSession) bool { return s.key() == key })
}

func (m *OS) navWorkspaceName(s *navSession, ws int) string {
	n := strconv.Itoa(m.workspaceDisplayNumber(ws))
	if name := printableTitle(s.WorkspaceNames[ws]); name != "" {
		return n + " " + name
	}
	return n
}

func (m *OS) navMachine(s *navSession) string {
	if s.Host != "" {
		return s.Host
	}
	return m.attachedMachine()
}

func (m *OS) navigatorPlan() (navPlan, bool) {
	nav := &m.navigator
	if nav.mark == nil {
		return navPlan{}, false
	}
	blocked := func(why string) (navPlan, bool) { return navPlan{Blocked: why}, true }
	rows := m.navigatorRows()
	if nav.list.Cursor < 0 || nav.list.Cursor >= len(rows) {
		return blocked("Nothing is under the cursor.")
	}
	dst := rows[nav.list.Cursor]
	si := m.navSessionIndex(nav.mark.Session)
	if si < 0 {
		return blocked("The marked session is gone.")
	}
	src, to := &nav.sessions[si], &nav.sessions[dst.Session]
	switch {
	case nav.loading:
		return blocked("Still reading the other sessions.")
	case to.Note != "" || src.Note != "":
		return blocked("That session could not be read.")
	case m.navMachine(src) != m.navMachine(to):
		return blocked("Panes and workspaces move between sessions on one machine only.")
	}
	mv := navMove{Host: m.navMachine(src), FromSession: src.Name, ToSession: to.Name, Side: "right"}
	plan := navPlan{places: map[string]navPlace{}}
	var what string
	switch nav.mark.Kind {
	case navRowPane:
		pi := slices.IndexFunc(src.Panes, func(p navPane) bool { return p.ID == nav.mark.Pane })
		if pi < 0 {
			return blocked("The marked pane is gone.")
		}
		p := &src.Panes[pi]
		what = src.paneName(p)
		if p.Stays != "" && src != to {
			return blocked(what + " cannot leave its session: " + p.Stays + ".")
		}
		mv.Windows = []string{p.ID}
		mv.Return = p.Workspace
		plan.places[p.ID] = src.placeOf(p.ID)
		plan.srcName = src.WorkspaceNames[p.Workspace]
		alone := src.panesOn(p.Workspace) == 1
		var where string
		switch dst.Kind {
		case navRowPane:
			target := &to.Panes[dst.Pane]
			if target.ID == p.ID {
				return blocked("That is the marked pane.")
			}
			mv.Workspace, mv.Beside = target.Workspace, target.ID
			where = fmt.Sprintf("beside %s in %s, workspace %s", to.paneName(target), to.label(), m.navWorkspaceName(to, mv.Workspace))
		case navRowWorkspace:
			if src == to && dst.Workspace == p.Workspace {
				return blocked(what + " is already in that workspace.")
			}
			mv.Workspace = dst.Workspace
			where = fmt.Sprintf("workspace %s of %s", m.navWorkspaceName(to, mv.Workspace), to.label())
		default:
			if src == to {
				return blocked(what + " is already in this session. Pick a workspace or a pane.")
			}
			mv.Workspace = to.shownWorkspace()
			where = fmt.Sprintf("workspace %s of %s, the one it shows", m.navWorkspaceName(to, mv.Workspace), to.label())
		}
		plan.Text = what + " lands " + where + "." + navDropsName(alone && (src != to || mv.Workspace != p.Workspace), plan.srcName)
		plan.Done = what + " moved " + where + "."
		plan.emptied = alone
	case navRowWorkspace:
		var landing string
		ids := []string(nil)
		markWS, ok := nav.mark.workspaceIn(src)
		if !ok {
			return blocked("The marked workspace is gone.")
		}
		for i := range src.Panes {
			p := &src.Panes[i]
			if p.Workspace != markWS {
				continue
			}
			if p.Stays != "" && src != to {
				return blocked(fmt.Sprintf("%s cannot leave its session: %s. Nothing would move.", src.paneName(p), p.Stays))
			}
			ids = append(ids, p.ID)
			plan.places[p.ID] = src.placeOf(p.ID)
		}
		if len(ids) == 0 {
			return blocked("The marked workspace is empty.")
		}
		mv.Windows, mv.Return = ids, markWS
		plan.srcName = src.WorkspaceNames[markWS]
		plan.emptied = true
		what = "workspace " + m.navWorkspaceName(src, markWS)
		panes := plural.Count(len(ids), "pane")
		target := dst.Workspace
		if dst.Kind == navRowPane {
			target = to.Panes[dst.Pane].Workspace
		}
		switch {
		case dst.Kind != navRowSession && src == to:
			if target == markWS {
				return blocked("That is the marked workspace.")
			}
			plan.oldWS = src.workspaces()
			mv.Order = navReorderOrder(plan.oldWS, markWS, target)
			side := "after"
			if slices.Index(plan.oldWS, markWS) > slices.Index(plan.oldWS, target) {
				side = "before"
			}
			landing = fmt.Sprintf("just %s workspace %s in %s", side, m.navWorkspaceName(to, target), to.label())
			plan.Text = fmt.Sprintf("%s (%s) is reordered %s.", what, panes, landing)
			plan.Done = fmt.Sprintf("%s reordered %s.", what, landing)
		case dst.Kind != navRowSession:
			mv.Workspace = target
			landing = fmt.Sprintf("workspace %s of %s", m.navWorkspaceName(to, target), to.label())
			plan.Text = fmt.Sprintf("%s (%s) merges into the existing %s.", what, panes, landing) + navDropsName(true, plan.srcName)
			plan.Done = fmt.Sprintf("%s merged into %s.", what, landing)
		case src == to:
			return blocked(what + " is already in this session. Pick a workspace to reorder it.")
		default:
			free, ok := to.freeWorkspace()
			if !ok {
				return blocked(fmt.Sprintf("%s is full (%d/%d ws). Close or move a workspace out first.", to.label(), len(to.workspaces()), to.capacity()))
			}
			mv.Workspace = free
			if plan.srcName != "" {
				mv.Names = []navName{{Session: to.Name, Workspace: free, Name: plan.srcName}}
			}
			room := fmt.Sprintf("%d/%d ws", len(to.workspaces())+1, to.capacity())
			if len(to.workspaces())+1 == to.capacity() {
				room = fmt.Sprintf("%d/%d FULL", to.capacity(), to.capacity())
			}
			landing = fmt.Sprintf("a new workspace %s of %s (%s)", m.navWorkspaceName(to, free), to.label(), room)
			plan.Text = fmt.Sprintf("%s (%s) lands as %s, kept together.", what, panes, landing)
			plan.Done = fmt.Sprintf("%s moved to %s.", what, landing)
		}
	default:
		return blocked("Mark a pane or a workspace.")
	}
	plan.Move = mv
	return plan, true
}

func (p navPlan) inverse(res navMoveResult, err error) (navUndo, bool) {
	mv := p.Move
	u := navUndo{Label: p.Done}
	if mv.Order != nil {
		if err != nil || len(p.oldWS) != len(mv.Order) {
			return u, false
		}
		back := make([]int, len(p.oldWS))
		for i, ws := range mv.Order {
			back[slices.Index(p.oldWS, ws)] = p.oldWS[i]
		}
		u.Moves = []navMove{{Host: mv.Host, FromSession: mv.FromSession, ToSession: mv.FromSession, Order: back}}
		return u, true
	}
	if len(res.Moved) == 0 {
		return u, false
	}
	pl := p.places[mv.Windows[0]]
	back := navMove{Host: mv.Host, FromSession: mv.ToSession, ToSession: pl.session, Windows: res.Moved, Return: mv.Workspace}
	switch {
	case p.emptied && len(res.Moved) == len(mv.Windows):
		back.Restore = &navRestore{Workspace: pl.workspace, Name: p.srcName}
	default:
		back.Workspace = pl.workspace
		if len(mv.Windows) == 1 {
			switch {
			case pl.above != "":
				back.Beside, back.Side = pl.above, "down"
			case pl.below != "":
				back.Beside, back.Side = pl.below, "up"
			}
		}
	}
	u.Moves = []navMove{back}
	return u, true
}

func navReorderOrder(existing []int, src, dst int) []int {
	before := slices.Index(existing, src) > slices.Index(existing, dst)
	var order []int
	for _, ws := range existing {
		if ws == src {
			continue
		}
		if ws == dst && before {
			order = append(order, src)
		}
		order = append(order, ws)
		if ws == dst && !before {
			order = append(order, src)
		}
	}
	if !slices.Contains(order, src) {
		order = append(order, src)
	}
	return order
}

func navDropsName(drops bool, name string) string {
	if !drops || name == "" {
		return ""
	}
	return fmt.Sprintf(" Its workspace %q closes up and the name goes; undo puts it back.", name)
}

func (s *navSession) panesOn(ws int) int {
	n := 0
	for _, p := range s.Panes {
		if p.Workspace == ws {
			n++
		}
	}
	return n
}

func (mk *navMark) workspaceIn(s *navSession) (int, bool) {
	i := slices.IndexFunc(s.Panes, func(p navPane) bool { return p.ID == mk.Pane })
	if i < 0 {
		return 0, false
	}
	return s.Panes[i].Workspace, true
}

// NavigatorMoveDoneMsg is the answer of a navigator move.
type NavigatorMoveDoneMsg struct {
	Gen    uint64
	Notice string
	Err    error
	Undo   *navUndo
}

// NavigatorMark marks the pane or workspace under the cursor to move, or
// takes the mark off when it is marked already.
func (m *OS) NavigatorMark() {
	nav := &m.navigator
	rows := m.navigatorRows()
	if nav.list.Cursor < 0 || nav.list.Cursor >= len(rows) || nav.moving {
		return
	}
	r := rows[nav.list.Cursor]
	nav.notice = ""
	if m.DaemonClient == nil {
		nav.notice = "Moving needs the daemon: this client has none."
		m.MarkAllDirty()
		return
	}
	if r.Kind == navRowSession {
		nav.notice = "Mark a pane or a workspace, not a session."
		m.MarkAllDirty()
		return
	}
	s := &nav.sessions[r.Session]
	mark := navMark{Session: s.key(), Kind: r.Kind}
	if r.Kind == navRowPane {
		mark.Pane = s.Panes[r.Pane].ID
	} else if i := slices.IndexFunc(s.Panes, func(p navPane) bool { return p.Workspace == r.Workspace }); i >= 0 {
		mark.Pane = s.Panes[i].ID
	}
	if nav.mark != nil && *nav.mark == mark {
		nav.mark = nil
	} else {
		nav.mark = &mark
	}
	m.MarkAllDirty()
}

// NavigatorMarked reports whether a pane or workspace is marked.
func (m *OS) NavigatorMarked() bool { return m.navigator.mark != nil }

// NavigatorClearMark drops the mark and reports whether there was one.
func (m *OS) NavigatorClearMark() bool {
	if m.navigator.mark == nil {
		return false
	}
	m.navigator.mark = nil
	m.navigator.notice = ""
	m.MarkAllDirty()
	return true
}

// NavigatorMoveMarked moves the marked pane or workspace to the row under the
// cursor, as the preview says.
func (m *OS) NavigatorMoveMarked() tea.Cmd {
	nav := &m.navigator
	if nav.mark == nil || nav.moving || m.DaemonClient == nil {
		return nil
	}
	plan, ok := m.navigatorPlan()
	if !ok {
		return nil
	}
	if plan.Blocked != "" {
		nav.notice = "Cannot move: " + plan.Blocked
		m.MarkAllDirty()
		return nil
	}
	nav.moving = true
	nav.notice = "Moving: " + plan.Text
	m.MarkAllDirty()
	return m.navigatorRun(plan.Move, plan, true)
}

// NavigatorUndo puts the newest move of this navigator back.
func (m *OS) NavigatorUndo() tea.Cmd {
	nav := &m.navigator
	if nav.moving {
		return nil
	}
	if len(nav.undo) == 0 {
		nav.notice = "Nothing to undo."
		m.MarkAllDirty()
		return nil
	}
	u := nav.undo[len(nav.undo)-1]
	nav.undo = nav.undo[:len(nav.undo)-1]
	nav.moving = true
	nav.notice = "Undoing: " + u.Label
	m.MarkAllDirty()
	mover, gen := m.navMoverInUse(), nav.gen
	return func() tea.Msg {
		note := ""
		for _, mv := range u.Moves {
			res, err := mover.Move(mv)
			if err != nil {
				msg := NavigatorMoveDoneMsg{Gen: gen, Notice: "Undo failed: " + err.Error(), Err: err}
				if len(res.Moved) == 0 {
					msg.Notice += " (it stays on the undo list)"
					msg.Undo = &u
				}
				return msg
			}
			note = res.Note
		}
		msg := NavigatorMoveDoneMsg{Gen: gen, Notice: "Undone: " + u.Label}
		if note != "" {
			msg.Notice += " But " + note
		}
		return msg
	}
}

func (m *OS) navigatorRun(mv navMove, plan navPlan, record bool) tea.Cmd {
	mover, gen := m.navMoverInUse(), m.navigator.gen
	return func() tea.Msg {
		res, err := mover.Move(mv)
		msg := NavigatorMoveDoneMsg{Gen: gen, Notice: "Moved: " + plan.Done, Err: err}
		if err != nil {
			msg.Notice = navMoveFailure(mv, res, err)
		} else if res.Note != "" {
			msg.Notice = "Moved, but " + res.Note
		}
		if u, ok := plan.inverse(res, err); ok && record {
			msg.Undo = &u
		}
		return msg
	}
}

func navMoveFailure(mv navMove, res navMoveResult, err error) string {
	switch {
	case mv.Order != nil:
		return fmt.Sprintf("Reorder failed: %v", err)
	case len(res.Moved) > 0 && len(res.Moved) < len(mv.Windows):
		return fmt.Sprintf("Moved %d of %s, then failed: %v", len(res.Moved), plural.Count(len(mv.Windows), "pane"), err)
	case len(res.Moved) == len(mv.Windows) && len(mv.Windows) > 0:
		return fmt.Sprintf("Moved, but %v", err)
	}
	return fmt.Sprintf("Move failed: %v", err)
}

// ApplyNavigatorMoveDone shows how a move went, keeps its undo, and reads
// the sessions again.
func (m *OS) ApplyNavigatorMoveDone(msg NavigatorMoveDoneMsg) tea.Cmd {
	nav := &m.navigator
	if !nav.open || msg.Gen != nav.gen {
		return nil
	}
	nav.moving = false
	nav.notice = msg.Notice
	if msg.Undo != nil {
		nav.undo = append(nav.undo, *msg.Undo)
		if over := len(nav.undo) - navUndoDepth; over > 0 {
			nav.undo = nav.undo[over:]
		}
	}
	if msg.Err == nil || msg.Undo != nil {
		nav.mark = nil
	}
	before, had := m.navigatorSelectedKey()
	fresh := m.navigatorSessions()
	for i := range fresh {
		if j := m.navSessionIndex(fresh[i].key()); j >= 0 && fresh[i].Current {
			fresh[i].Title = nav.sessions[j].Title
		}
	}
	nav.sessions = fresh
	if nav.cancel != nil {
		nav.cancel()
	}
	nav.gen++
	nav.loading = m.DaemonClient != nil
	if had && m.navigatorHasKey(before) {
		m.navigatorSelectKey(before)
	}
	m.MarkAllDirty()
	if m.DaemonClient == nil {
		return nil
	}
	return m.navigatorLoad()
}

func (m *OS) navigatorRefreshCurrent() {
	nav := &m.navigator
	if !nav.open {
		return
	}
	i := slices.IndexFunc(nav.sessions, func(s navSession) bool { return s.Current })
	if i < 0 {
		return
	}
	before, had := m.navigatorSelectedKey()
	fresh := m.navigatorCurrentSession()
	fresh.Title = nav.sessions[i].Title
	nav.sessions[i] = fresh
	if had && m.navigatorHasKey(before) {
		m.navigatorSelectKey(before)
	}
	m.MarkAllDirty()
}

func (m *OS) navMarkedRow(r navRow) bool {
	nav := &m.navigator
	if nav.mark == nil {
		return false
	}
	s := &nav.sessions[r.Session]
	switch {
	case s.key() != nav.mark.Session || r.Kind != nav.mark.Kind:
		return false
	case r.Kind == navRowPane:
		return s.Panes[r.Pane].ID == nav.mark.Pane
	}
	ws, ok := nav.mark.workspaceIn(s)
	return ok && r.Workspace == ws
}

func navStays(host, kind, pty string, popup bool) string {
	switch {
	case popup:
		return "it is a popup"
	case pty == "":
		return "it has no process"
	case host != "":
		return "it runs on " + host
	case kind == session.WindowKindTML:
		return "it shows a TML surface"
	}
	return ""
}

func (m *OS) navigatorQuietNotice() {
	if !m.navigator.moving {
		m.navigator.notice = ""
	}
}

func (m *OS) navigatorFooter() string {
	nav := &m.navigator
	switch {
	case nav.notice != "":
		head, _, _ := strings.Cut(nav.notice, ":")
		return head
	case nav.loading:
		return "Reading the other sessions…"
	}
	return ""
}

func (m *OS) navigatorLanding(preview []string, width, height int, bg color.Color, pal chromekit.Palette) []string {
	plan, ok := m.navigatorPlan()
	notice := m.navigator.notice
	if !ok && notice == "" {
		return preview
	}
	k := navRowInks(bg, pal)
	pad := k.ink(k.fg).Render(" ")
	var out []string
	section := func(ink color.Color, head, text string) {
		out = append(out, pad+k.ink(ink).Bold(true).Render(head))
		for l := range strings.SplitSeq(ansi.Wordwrap(text, max(width-2, 8), ""), "\n") {
			out = append(out, pad+k.ink(k.fg).Render(l))
		}
		out = append(out, pad+overlay.DashRule(width-2, bg, pal))
	}
	if notice != "" {
		section(k.current, "Last move", notice)
	}
	switch {
	case !ok:
	case plan.Blocked != "":
		section(pal.Warning, "Cannot move here", plan.Blocked)
	default:
		section(k.accent, "Move preview", plan.Text)
	}
	out = append(out, preview...)
	return out[:min(len(out), max(height, 1))]
}
