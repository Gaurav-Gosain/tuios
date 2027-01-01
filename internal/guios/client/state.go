package client

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const defaultProject = "sessions"

type sessionRow struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Dir         string `json:"dir"`
	Space       string `json:"space"`
	DisplayName string `json:"display_name"`
	Accent      string `json:"accent"`
	Created     int64  `json:"created"`
	LastActive  int64  `json:"last_active"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Worktree    *struct {
		Repo      string `json:"repo"`
		RepoRoot  string `json:"repo_root"`
		Branch    string `json:"branch"`
		Path      string `json:"path"`
		Main      bool   `json:"main"`
		Locked    bool   `json:"locked"`
		LockStale bool   `json:"lock_stale"`
	} `json:"worktree"`
}

type windowRow = session.WindowRow

type stateKeeper struct {
	c *Client

	convGen atomic.Uint64

	buildMu     sync.Mutex
	mu          sync.Mutex
	state       *proto.State
	layouts     map[string]*proto.Layout
	trees       map[string]treeInfo
	shown       map[string][]windowRow
	prevFocus   map[string]string
	pending     map[string]pendingSplit
	floated     map[string]session.FloatSlot
	zoom        map[string]string
	baseFocus   map[string]string
	column      map[string]string
	unread      map[string]bool
	viewed      string
	started     int64
	paneSession map[string]string
	sessionName map[string]string
	lastCmd     map[string]string
	closing     map[string]bool

	kick       chan struct{}
	afterState []func(error)
	dirty      map[string]bool
}

func newStateKeeper(c *Client) *stateKeeper {
	k := &stateKeeper{c: c, layouts: map[string]*proto.Layout{}, trees: map[string]treeInfo{}, zoom: map[string]string{}, baseFocus: map[string]string{}, column: map[string]string{}, unread: map[string]bool{},
		shown: map[string][]windowRow{}, prevFocus: map[string]string{}, pending: map[string]pendingSplit{},
		floated: map[string]session.FloatSlot{}, paneSession: map[string]string{}, sessionName: map[string]string{}, lastCmd: map[string]string{}, kick: make(chan struct{}, 1),
		closing: map[string]bool{},
		started: time.Now().UnixMilli()}
	k.loadLayouts()
	return k
}

func (k *stateKeeper) lookup(pane string) (sid, name string, ok bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	sid, ok = k.paneSession[pane]
	if !ok {
		if n, isSession := k.sessionName[proto.BoxOwner(pane)]; isSession {
			return pane, n, true
		}
		return "", "", false
	}
	return sid, k.sessionName[proto.BoxOwner(sid)], true
}

func (k *stateKeeper) nameOf(sid string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if n, ok := k.sessionName[proto.BoxOwner(sid)]; ok {
		return n
	}
	return sid
}

func (k *stateKeeper) build() (*proto.State, error) {
	return k.buildChanged(nil, nil)
}

type sessionReads struct {
	windows, info *daemonclient.StateRead
	layouts       map[int]*daemonclient.StateRead
}

func (r sessionReads) tree(c *Client, name string, ws int) treeInfo {
	if r.info == nil {
		return c.st.readTree(name, ws)
	}
	read := func(verb string, params any) (json.RawMessage, error) {
		if verb == "session-info" {
			return r.info.Result, r.info.Err
		}
		if layout := r.layouts[ws]; layout != nil {
			return layout.Result, layout.Err
		}
		return c.verb(verb, params)
	}
	return session.ReadArrangeTree(read, name, ws, gridOf(ws))
}

func (k *stateKeeper) readChanges(dirty map[string]bool) (json.RawMessage, map[string]sessionReads, error) {
	reads := []*daemonclient.StateRead{{Verb: "list-sessions"}}
	byName := map[string]sessionReads{}
	add := func(verb string, params any) *daemonclient.StateRead {
		r := &daemonclient.StateRead{Verb: verb, Params: params}
		reads = append(reads, r)
		return r
	}
	for name, details := range dirty {
		if !details || name == "" {
			continue
		}
		byName[name] = sessionReads{
			windows: add("list-windows", map[string]any{"session": name, "rail": true}),
			info:    add("session-info", map[string]any{"session": name}),
			layouts: map[int]*daemonclient.StateRead{},
		}
	}
	for _, ss := range k.state.Sessions {
		name := k.sessionName[ss.ID]
		rs, ok := byName[name]
		if !ok || len(ss.Workspaces) < 2 {
			continue
		}
		for _, w := range ss.Workspaces {
			rs.layouts[w.N] = add("layout-tree", map[string]any{"session": name, "workspace": w.N})
		}
	}
	for name, rs := range byName {
		if len(rs.layouts) == 0 {
			rs.layouts[0] = add("layout-tree", map[string]any{"session": name})
		}
	}
	if err := k.c.vc.ReadState(reads); err != nil {
		return nil, nil, err
	}
	for _, rs := range byName {
		if r := rs.layouts[0]; r != nil {
			var meta struct {
				Workspace int `json:"workspace"`
			}
			if jsonx.Unmarshal(r.Result, &meta) == nil && meta.Workspace > 0 {
				rs.layouts[meta.Workspace] = r
			}
		}
	}
	return reads[0].Result, byName, reads[0].Err
}

func (k *stateKeeper) buildChanged(dirty map[string]bool, placements *[]func()) (*proto.State, error) {
	k.buildMu.Lock()
	defer k.buildMu.Unlock()
	var raw json.RawMessage
	var err error
	var changed map[string]sessionReads
	cached := map[string]proto.Session{}
	if k.state != nil && dirty != nil && !dirty[""] {
		for _, s := range k.state.Sessions {
			cached[s.ID] = s
		}
		raw, changed, err = k.readChanges(dirty)
	} else {
		raw, err = k.c.verb("list-sessions", nil)
	}
	if err != nil {
		return nil, err
	}
	var sl struct {
		Sessions []sessionRow `json:"sessions"`
	}
	if err := jsonx.Unmarshal(raw, &sl); err != nil {
		return nil, err
	}
	st := &proto.State{Started: k.started, Conversations: k.convGen.Load() + 1}
	var reaps []reap
	projects := map[string]bool{}
	paneSession := map[string]string{}
	reused := map[string]bool{}
	names := map[string]string{}
	home := ""
	if k.c.host == "" {
		home, _ = os.UserHomeDir()
	}
	for _, s := range sl.Sessions {
		names[s.ID] = s.Name
		space := s.Space
		if space == "" {
			space = defaultProject
		}
		project := k.c.projectID(space)
		if !projects[project] {
			projects[project] = true
			name := space
			if space == defaultProject {
				name = "Sessions"
			}
			st.Projects = append(st.Projects, proto.Project{ID: project, Name: name, Dir: home})
		}
		rs, refresh := changed[s.Name]
		if old, ok := cached[s.ID]; ok && !refresh && !dirty[k.sessionName[s.ID]] {
			old.Name, old.Project, old.Accent = userName(s.Name), project, s.Accent
			st.Sessions = append(st.Sessions, old)
			reused[s.ID] = true
			continue
		}
		var wraw json.RawMessage
		if refresh {
			wraw, err = rs.windows.Result, rs.windows.Err
		} else {
			wraw, err = k.c.verb("list-windows", map[string]any{"session": s.Name, "rail": true})
		}
		if err != nil {
			continue
		}
		var wl struct {
			Windows   []windowRow `json:"windows"`
			Focus     string      `json:"focused_window_id"`
			Workspace int         `json:"current_workspace"`
			Shell     string      `json:"shell"`
		}
		_ = jsonx.Unmarshal(wraw, &wl)
		ws := wl.Workspace
		if ws <= 0 {
			ws = 1
		}
		ks := proto.Session{ID: s.ID, Project: project, Name: userName(s.Name), Accent: s.Accent, Focus: wl.Focus, Workspace: ws}
		if w := s.Worktree; w != nil && w.Repo != "" {
			ks.Checkout = &proto.Checkout{Repo: w.Repo, RepoRoot: w.RepoRoot, Branch: w.Branch, Path: w.Path, Linked: !w.Main,
				Locked: w.Locked, LockStale: w.LockStale}
		}
		ti := rs.tree(k.c, s.Name, ws)
		gone, hide, end := exitedIn(wl.Windows, ws)
		goneID := goneIDs(gone)
		boxWS := scratchShown(wl.Windows, wl.Focus)
		if boxWS > 0 {
			ks.Focus = k.under(s.ID, wl.Windows, ws)
		}
		var boxed []windowRow
		if len(gone) > 0 {
			reaps = append(reaps, reap{session: s.Name, windows: gone, end: end && !ti.TUI})
		}
		var shown []windowRow
		var minimized []minimizedPane
		counts := map[int]*proto.Workspace{}
		for _, w := range wl.Windows {
			paneSession[w.ID] = s.ID
			if w.Scratch && session.IsScratchWorkspace(w.Workspace) && !(hide && slices.Contains(goneID, w.ID)) {
				p := k.pane(w)
				p.Workspace = w.Workspace
				p.ScratchName = w.ScratchName
				ks.Scratch = append(ks.Scratch, p)
				if w.Workspace == boxWS {
					boxed = append(boxed, w)
				}
			}
			if w.Popup && !w.Scratch {
				if w.Workspace == ws && !(hide && slices.Contains(goneID, w.ID)) {
					p := k.pane(w)
					p.PopupWidth, p.PopupHeight = w.PopupWidth, w.PopupHeight
					ks.Popups = append(ks.Popups, p)
				}
				continue
			}
			if w.Rail != "" && !(hide && slices.Contains(goneID, w.ID)) {
				p := k.pane(w)
				ks.RailPane, ks.RailKey = &p, w.Rail
			}
			if w.Scratch || w.Rail != "" || hide && slices.Contains(goneID, w.ID) {
				continue
			}
			p := k.pane(w)
			p.Shell = wl.Shell
			cw := counts[w.Workspace]
			if cw == nil {
				cw = &proto.Workspace{N: w.Workspace, Status: proto.Idle, PaneStatus: map[string]proto.Status{}}
				counts[w.Workspace] = cw
			}
			cw.Panes++
			if !w.Minimized {
				cw.PaneIDs = append(cw.PaneIDs, w.ID)
			}
			cw.PaneStatus[w.ID] = p.Status
			if w.Minimized && w.Stack == "" {
				cw.Minimized++
			}
			cw.Unread = cw.Unread || p.Unread
			if statusRank(p.Status) > statusRank(cw.Status) {
				cw.Status = p.Status
			}
			if w.Minimized || w.Workspace != ws {
				if w.Minimized && w.Workspace == ws && w.Stack != "" {
					ks.Stacked = append(ks.Stacked, p)
				} else if w.Minimized && w.Workspace == ws {
					minimized = append(minimized, minimizedPane{p: p, at: w.MinimizedAt})
				}
				if !w.Minimized {
					p.Workspace = w.Workspace
					ks.Others = append(ks.Others, p)
				}
				continue
			}
			if w.Zoomed {
				ti.ZoomByTUI = w.ID
			}
			shown = append(shown, w)
			ks.Panes = append(ks.Panes, p)
		}
		ks.Minimized = minimizedOrder(minimized)
		ks.TUI = ti.TUI
		k.lay(&ks, s.Name, shown, &ti, placements)
		if cw := counts[ws]; cw != nil {
			cw.Layout = ks.Layout.Clone()
			cw.Focus = ks.Focus
		}
		for n, cw := range counts {
			if n != ws && len(cw.PaneIDs) > 1 {
				cw.Layout = workspaceLayout(rs.tree(k.c, s.Name, n), cw.PaneIDs)
			}
		}
		ks.Workspaces = workspaceList(counts, ws, ti)
		if len(boxed) > 0 {
			ks.Box = k.box(&ks, s.Name, wl.Focus, boxWS, boxed, rs, placements)
			for _, w := range boxed {
				paneSession[w.ID] = ks.Box.ID
			}
		} else if boxWS == 0 {
			k.mu.Lock()
			k.baseFocus[s.ID] = wl.Focus
			k.mu.Unlock()
		}
		if i := proto.Lead(ks.Panes, ks.Focus); i >= 0 && i < len(ks.Panes) {
			ks.Pane = ks.Panes[i]
			ks.Lead = ks.Panes[i].ID
		}
		if ks.Pane.Dir == "" {
			for _, w := range wl.Windows {
				if w.Rail == "" && filepath.IsAbs(w.Cwd) {
					ks.Pane.Dir = w.Cwd
					break
				}
			}
		}
		if d := expandHome(s.Dir, home); ks.Pane.Dir == "" && home != "" && filepath.IsAbs(d) {
			ks.Pane.Dir = d
		}
		st.Sessions = append(st.Sessions, ks)
	}
	sort.SliceStable(st.Projects, func(i, j int) bool {
		a, b := k.c.spaceOf(st.Projects[i].ID), k.c.spaceOf(st.Projects[j].ID)
		if (a == defaultProject) != (b == defaultProject) {
			return a == defaultProject
		}
		return a < b
	})
	k.mu.Lock()
	for pane, id := range k.paneSession {
		if reused[proto.BoxOwner(id)] && paneSession[pane] == "" {
			paneSession[pane] = id
		}
	}
	k.paneSession, k.sessionName = paneSession, names
	st.Viewed = k.viewed
	k.state = st
	k.forgetExits(paneSession)
	k.mu.Unlock()
	k.reap(reaps)
	return st, nil
}

func scratchShown(wins []windowRow, focus string) int {
	for _, w := range wins {
		if w.ID == focus && w.Scratch && session.IsScratchWorkspace(w.Workspace) {
			return w.Workspace
		}
	}
	return 0
}

func (k *stateKeeper) under(sid string, wins []windowRow, ws int) string {
	k.mu.Lock()
	last := k.baseFocus[sid]
	k.mu.Unlock()
	first := ""
	for _, w := range wins {
		if w.Workspace != ws || w.Minimized || w.Scratch || w.Rail != "" {
			continue
		}
		if w.ID == last {
			return last
		}
		if first == "" {
			first = w.ID
		}
	}
	return first
}

func (k *stateKeeper) box(under *proto.Session, name, focus string, ws int, wins []windowRow, rs sessionReads, placements *[]func()) *proto.Session {
	b := &proto.Session{ID: proto.BoxID(under.ID, ws), Project: under.Project, Accent: under.Accent, Workspace: ws, Focus: focus, TUI: under.TUI}
	for _, p := range under.Scratch {
		if p.Workspace == ws {
			b.Panes = append(b.Panes, p)
			b.Name = p.ScratchName
		}
	}
	if b.Name == "" {
		b.Name = config.DefaultScratchName
	}
	ti := rs.tree(k.c, name, ws)
	for _, w := range wins {
		if w.Zoomed {
			ti.ZoomByTUI = w.ID
		}
	}
	k.lay(b, name, wins, &ti, placements)
	if i := proto.Lead(b.Panes, b.Focus); i >= 0 && i < len(b.Panes) {
		b.Pane, b.Lead = b.Panes[i], b.Panes[i].ID
	}
	return b
}

func (k *stateKeeper) lay(ks *proto.Session, name string, shown []windowRow, ti *treeInfo, placements *[]func()) {
	ks.Layout = k.layoutOf(ks.ID, name, shown, ks.Focus, ti, placements)
	ks.LayoutMode = ti.Mode()
	if a := ti.Arrange(shown, ks.Focus); ks.LayoutMode != modeBSP || len(a.Float) > 0 {
		ks.Arrange = a
		k.settle(name, ti, shown, ks.Focus, a)
	}
	ks.Zoomed = ti.ZoomByTUI
	k.mu.Lock()
	defer k.mu.Unlock()
	at := onWorkspace(ks.ID, ti.WS)
	if z := k.zoom[at]; ks.Zoomed == "" && z != "" {
		away := slices.ContainsFunc(ks.Others, func(p proto.Pane) bool { return p.ID == z })
		if z != ks.Focus && !away && contains(ids(shown), ks.Focus) && session.ZoomFollowsFocus() {
			z = ks.Focus
			k.zoom[at] = z
		}
		if contains(ids(shown), z) {
			ks.Zoomed = z
		}
	}
	k.trees[ks.ID], k.shown[ks.ID] = *ti, shown
}

func onWorkspace(sid string, ws int) string { return sid + "@" + strconv.Itoa(ws) }

func (k *stateKeeper) pane(w windowRow) proto.Pane {
	title := w.DisplayName
	if title == "" {
		title = w.Title
	}
	proc := w.Foreground
	if proto.IsShellName(proc) {
		proc = ""
	}
	if proc == "" && w.RunningCmdline != "" {
		proc = proto.ShortCommand(w.RunningCmdline)
	}
	lastCmd := proto.ShortCommand(w.LastCmdline)
	k.mu.Lock()
	if lastCmd != "" {
		k.lastCmd[w.ID] = lastCmd
	} else if proc != "" {
		k.lastCmd[w.ID] = proc
	}
	if lastCmd == "" {
		lastCmd = k.lastCmd[w.ID]
	}
	k.mu.Unlock()
	p := proto.Pane{
		ID: w.ID, Title: title, Dir: w.Cwd, Cols: w.Width, Rows: w.Height, PID: w.PID,
		Process: proc, LastCommand: lastCmd, Agent: w.Harness, Message: w.AgentMsg, Kind: w.AgentKind, Progress: -1,
		Status: proto.Idle, Since: w.AgentAt / int64(time.Millisecond), Host: w.Host,
		Named: w.CustomName != "", Running: proc != "", Stack: w.Stack, StackIndex: w.StackIndex,
		AgentState: w.Agent, AgentReason: w.AgentReason, AgentAt: w.AgentAt,
	}
	if w.Agent == "working" && w.AgentReason == "silent" {
		p.AgentState = "unknown"
	}
	if w.Kind == "tml" {
		p.Surface = w.Surface
		p.Process, p.Running = "", false
	}
	if w.Kind == "web" {
		p.URL = w.URI
		p.Process, p.Running = "", false
		if !p.Named {
			p.Title = ""
		}
	}
	if p.Process == "" && title != "" && !strings.HasPrefix(title, "Terminal ") && !looksLikePrompt(title) && !proto.IsShellName(title) {
		p.Process = title
	}
	switch {
	case w.Agent == "working" && w.AgentReason == "silent":
	case w.Agent == "working":
		p.Status = proto.Working
	case w.Agent == "needs_input":
		p.Status = proto.Waiting
		p.Unread = true
	case w.Agent == "errored":
		p.Status = proto.Failed
		p.Unread = true
	case w.Agent == "done":
		k.mu.Lock()
		if _, seen := k.unread[w.ID]; !seen {
			k.unread[w.ID] = true
		}
		p.Unread = k.unread[w.ID]
		k.mu.Unlock()
	default:
		k.mu.Lock()
		delete(k.unread, w.ID)
		k.mu.Unlock()
	}
	if g, ok := gitstate.Read(p.WorkDir()); ok && p.WorkDir() != "" {
		gi := &proto.GitInfo{Root: g.Root, Upstream: g.Upstream, Ahead: g.Ahead, Behind: g.Behind}
		if !g.Detached {
			gi.Branch = g.Branch
		} else {
			gi.Head = g.Branch
		}
		p.Git = gi
	}
	for _, r := range w.Program {
		rec := proto.Record{Progress: -1}
		b, _ := jsonx.Marshal(r)
		_ = jsonx.Unmarshal(b, &rec)
		p.Records = append(p.Records, rec)
	}
	if w.Exited && w.KeepOpen {
		p.Status, p.ExitCode = proto.Exited, w.ExitCode
		if w.Signal > 0 {
			p.ExitCode = 128 + w.Signal
		}
	}
	return p
}

func (k *stateKeeper) seen(sid string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.viewed = sid
	for pane, s := range k.paneSession {
		if s == sid && k.unread[pane] {
			k.unread[pane] = false
		}
	}
}

func contains(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func expandHome(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

func layoutsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "guios", "layouts.json")
}

func (k *stateKeeper) loadLayouts() {
	b, err := os.ReadFile(layoutsPath())
	if err == nil {
		_ = jsonx.Unmarshal(b, &k.layouts)
	}
	if k.layouts == nil {
		k.layouts = map[string]*proto.Layout{}
	}
}

func (k *stateKeeper) watch() {
	vc, err := k.c.dial()
	if err != nil {
		k.c.end()
		return
	}
	defer vc.Close()
	for _, key := range ThemeOptions {
		if v, ok := sessionOption(vc, key); ok {
			k.c.emit(proto.Message{Event: "daemon", Daemon: &proto.DaemonEvent{Type: "option-set", Key: key, Value: v}})
		}
	}
	if err := subscribeKnown(vc, []string{
		"session-created", "session-closed", "session-labelled", "client-session-changed", "window-created", "window-closed",
		"window-retitled", "window-exit", "window-moved", "window-focused", "window-minimized", "window-restored",
		"agent-state", "agent-seen", "agent-meta", "notification", "bell", "attention", "prompt", "command-finished",
		"workspace-switched", "layout-changed",
		"window-foreground",
		"window-cwd",
		"transcript", "agent-message", "task-claimed", "task-finished", "task-changed", "agent-activity",
		"fan-verdict",
		"option-set",
		"tml-surface",
		"plugin-ui",
	}); err != nil {
		k.c.end()
		return
	}
	go k.emitter()
	var titles daemonclient.Titles
	for {
		line, err := vc.ReadEventLine(0)
		if err != nil {
			k.c.end()
			return
		}
		var ev struct {
			Type    string           `json:"type"`
			Session string           `json:"session"`
			Window  string           `json:"window"`
			Title   string           `json:"title"`
			Body    string           `json:"body"`
			Message string           `json:"message"`
			Key     string           `json:"key"`
			Value   string           `json:"value"`
			TML     *proto.TMLChange `json:"tml_surface"`
			Plugin  json.RawMessage  `json:"plugin_ui"`
		}
		_ = jsonx.Unmarshal(line, &ev)
		if ev.Type == "plugin-ui" {
			if len(ev.Plugin) > 0 {
				k.c.emit(proto.Message{Event: "daemon", Daemon: &proto.DaemonEvent{Type: ev.Type, PluginUI: ev.Plugin}})
			}
			continue
		}
		if ev.Type == "tml-surface" {
			if ev.TML != nil {
				k.c.emit(proto.Message{Event: "daemon", Daemon: &proto.DaemonEvent{Type: ev.Type, Session: ev.Session, Window: ev.Window, TML: ev.TML}})
			}
			continue
		}
		if ev.Type == "option-set" {
			if slices.Contains(ThemeOptions, ev.Key) {
				k.c.emit(proto.Message{Event: "daemon", Daemon: &proto.DaemonEvent{Type: ev.Type, Session: ev.Session, Key: ev.Key, Value: ev.Value}})
			}
			continue
		}
		switch ev.Type {
		case "window-retitled":
			if !titles.Moved(ev.Window, ev.Title) {
				continue
			}
		case "window-closed":
			titles.Forget(ev.Window)
		}
		debugf("event %s: %s", k.c.host, ev.Type)
		if ev.Type == "window-closed" || ev.Type == "agent-state" {
			k.convGen.Add(1)
		}
		switch ev.Type {
		case "agent-state", "agent-seen", "agent-meta", "attention", "window-closed", "window-created", "window-retitled",
			"transcript", "agent-message", "task-claimed", "task-finished", "task-changed", "agent-activity", "fan-verdict":
			k.c.emit(proto.Message{Event: "daemon", Daemon: &proto.DaemonEvent{Type: ev.Type, Session: ev.Session, Window: ev.Window}})
		}
		switch ev.Type {
		case "transcript", "agent-message", "task-claimed", "task-finished", "task-changed", "agent-activity", "fan-verdict":
			continue
		}
		if ev.Type == "notification" {
			k.c.emit(proto.Message{Event: "notice", Notice: &proto.Notice{Session: k.sessionOf(ev.Session), Pane: ev.Window, Title: ev.Title, Body: firstOf(ev.Body, ev.Message)}})
		}
		switch ev.Type {
		case "session-closed", "session-created", "session-labelled":
			k.request(ev.Session, false, nil)
		case "window-moved", "client-session-changed":
			k.request("", true, nil)
		default:
			k.request(ev.Session, true, nil)
		}
	}
}

// GoSynced completes a change after the subscription publishes a snapshot
// whose first read started after the command returned.
func (c *Client) GoSynced(method string, params any, done func(error)) {
	c.Go(method, params, func(err error) {
		if err != nil {
			done(err)
			return
		}
		var name string
		switch p := params.(type) {
		case proto.IDParams:
			_, name, _ = c.st.lookup(p.ID)
		case proto.FocusParams:
			name = c.st.nameOf(p.Session)
		case proto.ArrangeParams:
			name = c.st.nameOf(p.Session)
		case proto.WorkspaceParams:
			name = c.st.nameOf(p.Session)
		case proto.NameWorkspaceParams:
			name = c.st.nameOf(p.Session)
		case proto.RenameParams:
			name = p.Name
		}
		c.st.request(name, method != "rename", done)
	})
}

func (k *stateKeeper) request(name string, details bool, done func(error)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dirty == nil {
		k.dirty = map[string]bool{}
	}
	k.dirty[name] = details || k.dirty[name]
	if done != nil {
		k.afterState = append(k.afterState, done)
	}
	select {
	case k.kick <- struct{}{}:
	default:
	}
}

func (k *stateKeeper) emitter() {
	for {
		select {
		case <-k.kick:
		case <-k.c.closed:
			return
		}
		time.Sleep(30 * time.Millisecond)
		k.mu.Lock()
		select {
		case <-k.kick:
		default:
		}
		dirty := k.dirty
		k.dirty = nil
		callbacks := k.afterState
		k.afterState = nil
		k.mu.Unlock()
		var placements []func()
		st, err := k.buildChanged(dirty, &placements)
		if err == nil {
			k.c.emit(proto.Message{Event: "state", State: st})
		}
		for _, done := range callbacks {
			done(err)
		}
		if len(placements) > 0 {
			k.buildMu.Lock()
			if k.state == st {
				for _, place := range placements {
					place()
				}
			}
			k.buildMu.Unlock()
		}
	}
}

func (k *stateKeeper) sessionOf(name string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	for id, n := range k.sessionName {
		if n == name {
			return id
		}
	}
	return name
}

func (c *Client) sessionsInSpace(space string) ([]string, error) {
	if space == defaultProject {
		space = ""
	}
	raw, err := c.verb("list-sessions", nil)
	if err != nil {
		return nil, err
	}
	var sl struct {
		Sessions []sessionRow `json:"sessions"`
	}
	if err := jsonx.Unmarshal(raw, &sl); err != nil {
		return nil, err
	}
	var out []string
	for _, s := range sl.Sessions {
		if s.Space == space {
			out = append(out, s.Name)
		}
	}
	return out, nil
}

func (c *Client) setSpace(session, space string) error {
	if space == defaultProject {
		space = ""
	}
	_, err := c.verb("set-session-space", map[string]any{"session": session, "space": space})
	c.kickState()
	return err
}

func (c *Client) projectID(space string) string {
	if c.host == "" {
		return space
	}
	return c.host + "/" + space
}

func (c *Client) spaceOf(id string) string {
	if c.host == "" {
		return id
	}
	return strings.TrimPrefix(id, c.host+"/")
}

func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

func looksLikePrompt(t string) bool {
	at, colon := strings.IndexByte(t, '@'), strings.IndexByte(t, ':')
	return at > 0 && colon > at
}

// ThemeOptions are the session options that choose the tuios theme.
var ThemeOptions = []string{"appearance.theme", "appearance.theme_light"}

// SetThemeOption gives a theme option (ThemeOptions) value as tuios
// set-config does, on the session the app shows, or the daemon's default
// one. applied tells that a TUI on that session took it: the TUI then
// saved it to config.toml.
func (c *Client) SetThemeOption(key, value string) (applied bool, err error) {
	if !slices.Contains(ThemeOptions, key) {
		return false, errfmt.Errorf("%s is not a theme option", key)
	}
	c.viewMu.Lock()
	sid := c.viewing
	c.viewMu.Unlock()
	name := ""
	if sid != "" {
		name = c.st.nameOf(sid)
	}
	raw, err := c.verb("set-option", map[string]any{"session": name, "key": key, "value": value})
	if err != nil {
		return false, err
	}
	var res struct {
		Applied bool `json:"applied"`
	}
	_ = jsonx.Unmarshal(raw, &res)
	return res.Applied, nil
}

func sessionOption(vc *session.VerbClient, key string) (string, bool) {
	raw, err := vc.Call("get-option", map[string]any{"key": key})
	if err != nil {
		return "", false
	}
	var res struct {
		Value  string `json:"value"`
		Source string `json:"source"`
	}
	if jsonx.Unmarshal(raw, &res) != nil || res.Source != "session" {
		return "", false
	}
	return res.Value, true
}

var unknownEventType = regexp.MustCompile(`unknown event type ([a-z0-9-]+)`)

func subscribeKnown(vc *session.VerbClient, types []string) error {
	for range len(types) + 1 {
		_, err := vc.Call("subscribe", daemonclient.SubscribeParams(vc.Daemon(), types))
		if err == nil {
			return nil
		}
		m := unknownEventType.FindStringSubmatch(err.Error())
		if m == nil || !slices.Contains(types, m[1]) {
			return err
		}
		types = sortx.DeleteFunc(slices.Clone(types), func(t string) bool { return t == m[1] })
	}
	return errors.New("subscribe: no event type the daemon knows")
}

func userName(name string) string {
	rest, ok := strings.CutPrefix(name, "session-")
	if !ok || rest == "" {
		return name
	}
	digits, hex := true, len(rest) == 8
	for _, r := range rest {
		digits = digits && r >= '0' && r <= '9'
		hex = hex && (r >= '0' && r <= '9' || r >= 'a' && r <= 'f')
	}
	if digits || hex {
		return ""
	}
	return name
}

// Refresh builds the state anew: for what changes with no event, as a
// shell's folder after cd, when the person opens a view that shows it.
func (c *Client) Refresh() {
	c.kickState()
}

type minimizedPane struct {
	p  proto.Pane
	at int64
}

func minimizedOrder(in []minimizedPane) []proto.Pane {
	slices.SortStableFunc(in, func(a, b minimizedPane) int { return cmp.Compare(a.at, b.at) })
	out := make([]proto.Pane, len(in))
	for i, m := range in {
		out[i] = m.p
	}
	return out
}
