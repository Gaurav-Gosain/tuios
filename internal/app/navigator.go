package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
	uv "github.com/charmbracelet/ultraviolet"
)

const navTextLines = 40

const navMaxCaptures = 150

const (
	navCallTimeout = 2 * time.Second
	navLoadBudget  = 8 * time.Second
)

type navPane struct {
	ID          string
	Name        string
	Title       string
	Command     string
	Cwd         string
	Workspace   int
	Focused     bool
	AgentState  string
	Harness     string
	Cmdline     string
	DoneSeen    bool
	Subagents   int
	Text        []string
	lower       []string
	Styled      []string
	TextSkipped bool
	Stays       string
}

func (p *navPane) setText(text []string) {
	p.Text = text
	p.lower = make([]string, len(text))
	for i, t := range text {
		p.lower[i] = strings.ToLower(t)
	}
}

type navSession struct {
	SessionID      string
	Host           string
	Name           string
	Title          string
	Current        bool
	Note           string
	WorkspaceNames map[int]string
	Panes          []navPane
	Count          int
	Scratch        int
	Shell          string
	Bound          int
	Shown          int
}

func (s *navSession) key() string { return s.Host + "\x00" + s.Name }

func (s *navSession) keepAgentMarks(from *navSession) {
	for i := range s.Panes {
		p := &s.Panes[i]
		for j := range from.Panes {
			if c := &from.Panes[j]; c.ID == p.ID {
				p.AgentState, p.Harness, p.DoneSeen, p.Subagents = c.AgentState, c.Harness, c.DoneSeen, c.Subagents
				break
			}
		}
	}
}

func (s *navSession) workspaceLabel(ws, indexOffset int) string {
	n := strconv.Itoa(ws - indexOffset)
	if name := s.WorkspaceNames[ws]; name != "" {
		return n + " " + name
	}
	return n
}

func (s *navSession) workspaces() []int {
	var out []int
	for _, p := range s.Panes {
		if !slices.Contains(out, p.Workspace) {
			out = append(out, p.Workspace)
		}
	}
	slices.Sort(out)
	return out
}

type navRowKind int

const (
	navRowSession navRowKind = iota
	navRowWorkspace
	navRowPane
)

type navRow struct {
	Kind      navRowKind
	Session   int
	Workspace int
	Pane      int
	Snippet   string
}

type navigatorState struct {
	open      bool
	sessions  []navSession
	expanded  map[string]bool
	searching bool
	list      listnav.State
	loading   bool
	gen       uint64
	cancel    context.CancelFunc
	layout    string
	typeFirst bool
	mark      *navMark
	mover     navMover
	notice    string
	moving    bool
	undo      []navUndo

	gridVisible map[string]bool

	deep       map[string]string
	deepQuery  string
	deepGen    uint64
	deepCancel context.CancelFunc
	pendingCmd tea.Cmd
}

// NavigatorLoadedMsg is the answer of a detail load.
type NavigatorLoadedMsg struct {
	Gen      uint64
	Sessions []navSession
}

// NavigatorOpen reports whether the navigator is up.
func (m *OS) NavigatorOpen() bool { return m.navigator.open }

// NavigatorSearching reports whether the keyboard is in the search line.
func (m *OS) NavigatorSearching() bool { return m.navigator.searching }

// NavigatorTypeFirst reports whether the navigator opened on the search
// line (panes.navigator_search).
func (m *OS) NavigatorTypeFirst() bool { return m.navigator.typeFirst }

// NavigatorQuery is the search typed so far.
func (m *OS) NavigatorQuery() string { return m.navigator.list.Query.String() }

// OpenNavigator is the choose_tree action. It opens the tree on the current
// pane and starts the detail load.
func (m *OS) OpenNavigator() tea.Cmd {
	if m.learnOff(learnNoteSessions) {
		return nil
	}
	m.navigator.gen++
	typeFirst := m.UserConfig != nil && m.UserConfig.Panes.NavigatorSearch
	m.navigator = navigatorState{
		open:      true,
		gen:       m.navigator.gen,
		deepGen:   m.navigator.deepGen + 1,
		expanded:  map[string]bool{},
		sessions:  m.navigatorSessions(),
		layout:    m.navigatorLayoutChoice(),
		searching: typeFirst,
		typeFirst: typeFirst,
	}
	m.navigatorCursorToCurrent()
	m.MarkAllDirty()
	if m.DaemonClient == nil {
		return nil
	}
	m.navigator.loading = true
	return m.navigatorLoad()
}

func (m *OS) navigatorLayoutChoice() string {
	if m.navLayoutPick != "" {
		return m.navLayoutPick
	}
	if m.UserConfig == nil {
		return config.NavigatorLayoutTree
	}
	return m.UserConfig.Panes.NavigatorLayoutInUse()
}

// NavigatorCycleLayout steps the list to the next layout: tree, flat, cards, grid.
// The cursor stays on the row it was on, or on its pane when the tree row it
// was on is not listed in the new layout. This client keeps the choice for
// the next time the navigator opens.
func (m *OS) NavigatorCycleLayout() {
	nav := &m.navigator
	r, s, had := m.navigatorTarget()
	i := slices.Index(config.NavigatorLayouts, nav.layout)
	if i+1 == len(config.NavigatorLayouts) {
		nav.layout = navLayoutGrid
	} else {
		nav.layout = config.NavigatorLayouts[i+1]
	}
	nav.gridVisible = nil
	m.navLayoutPick = nav.layout
	nav.list.Cursor, nav.list.Scroll = 0, 0
	if had {
		if !m.navFlat() && r.Kind == navRowPane {
			nav.expanded[s.key()] = true
			parent := navRow{Kind: navRowWorkspace, Session: r.Session, Workspace: r.Workspace}
			nav.expanded[m.navRowKey(parent)] = true
		}
		if m.navFlat() && r.Kind != navRowPane {
			best := -1
			for j, p := range s.Panes {
				if r.Kind == navRowWorkspace && p.Workspace != r.Workspace {
					continue
				}
				if best < 0 || p.Focused {
					best = j
				}
			}
			if best >= 0 {
				r.Kind, r.Pane = navRowPane, best
			}
		}
		m.navigatorSelectKey(m.navRowKey(r))
	} else if !m.navSearch() {
		m.navigatorCursorToCurrent()
	}
	m.MarkAllDirty()
}

func (m *OS) navFlat() bool {
	return m.navGrid() || m.navSearch() || m.navigator.layout == config.NavigatorLayoutFlat || m.navigator.layout == config.NavigatorLayoutCards
}

func (m *OS) navCards() bool { return m.navigator.layout == config.NavigatorLayoutCards }

// CloseNavigator takes the navigator down and drops what it read.
func (m *OS) CloseNavigator() {
	if !m.navigator.open {
		return
	}
	if m.navigator.cancel != nil {
		m.navigator.cancel()
	}
	if m.navigator.deepCancel != nil {
		m.navigator.deepCancel()
	}
	m.navigator = navigatorState{gen: m.navigator.gen, deepGen: m.navigator.deepGen}
	m.MarkAllDirty()
}

func (m *OS) navigatorCursorToCurrent() {
	for i, r := range m.navigatorRows() {
		if r.Kind != navRowPane {
			continue
		}
		s := &m.navigator.sessions[r.Session]
		if s.Current && s.Panes[r.Pane].Focused {
			m.navigator.list.Cursor = i
			return
		}
	}
}

func (m *OS) navigatorSessions() []navSession {
	var out []navSession
	current := m.navigatorCurrentSession()
	tree := m.BuildSessionTree()
	seen := false
	for _, n := range tree.Sessions {
		if isRemoteNode(n) {
			continue
		}
		if n.IsCurrent || n.ID == current.Name {
			current.Title = n.Title
			out = append(out, current)
			seen = true
			continue
		}
		s := navSession{Name: n.ID, Title: n.Title, Count: n.WindowCount}
		for _, w := range n.Children {
			s.Panes = append(s.Panes, navPane{
				ID:         w.ID,
				Name:       w.Title,
				Workspace:  w.Workspace,
				AgentState: w.AgentState,
				Harness:    w.Harness,
				DoneSeen:   w.DoneSeen,
				Subagents:  w.Subagents,
			})
		}
		if len(s.Panes) > 0 {
			s.Count = len(s.Panes)
		}
		if m.DaemonClient != nil {
			if summaries := m.DaemonClient.SessionWindows(n.ID); summaries != nil {
				s.Scratch = session.ScratchPanes(summaries)
				s.Count = len(s.Panes)
			}
		}
		out = append(out, s)
	}
	if !seen {
		out = append([]navSession{current}, out...)
	}
	for _, h := range m.FederationHosts {
		if h.Name == m.attachedMachine() {
			continue
		}
		for _, fs := range h.Sessions {
			title := fs.Name
			if fs.DisplayName != "" {
				title = fs.DisplayName
			}
			s := navSession{Host: h.Name, Name: fs.Name, Title: title, Count: max(0, fs.WindowCount-fs.ScratchCount-fs.RailCount), Scratch: fs.ScratchCount}
			if h.Status != string(federation.StatusUp) {
				s.Note = h.Name + " is not reachable"
			}
			out = append(out, s)
		}
	}
	for i := range out {
		m.maskNavigatorPanes(&out[i])
	}
	return out
}

func (m *OS) maskNavigatorPanes(s *navSession) {
	if !m.privacy.on {
		return
	}
	for i := range s.Panes {
		p := &s.Panes[i]
		p.Text, p.lower, p.Styled = nil, nil, nil
		if m.panePrivateOn(s.Host, p.ID) {
			p.Name, p.Title, p.Cwd, p.Command, p.Cmdline = privateLabel, "", "", "", ""
		}
	}
}

func (m *OS) navigatorCurrentSession() navSession {
	name := m.SessionName
	if name == "" {
		name = "local"
	}
	s := navSession{Name: name, Title: name, Current: true, WorkspaceNames: map[int]string{}, Shell: m.navClientShell(), Bound: m.NumWorkspaces, Shown: m.CurrentWorkspace}
	maps.Copy(s.WorkspaceNames, m.WorkspaceNames)
	for i, w := range m.Windows {
		if w != nil && w.IsScratch {
			s.Scratch++
		}
		if w == nil || hiddenFromLists(w) {
			continue
		}
		cwd := w.Cwd
		if cwd == "" {
			cwd = w.DaemonCwd
		}
		state, seen := m.railAgentState(w.ID, w.AgentState, w.AgentCompletionSeq)
		s.Panes = append(s.Panes, navPane{
			ID:         w.ID,
			Name:       m.getWindowDisplayName(w),
			Title:      w.Title(),
			Command:    w.ForegroundCmd,
			Cwd:        cwd,
			Workspace:  w.Workspace,
			Focused:    i == m.FocusedWindow,
			AgentState: state,
			Harness:    w.AgentHarness,
			DoneSeen:   seen,
			Subagents:  w.AgentSubagents,
			Stays:      navStays(w.Host, w.Kind, w.PTYID, w.IsPopup),
		})
		last := &s.Panes[len(s.Panes)-1]
		if !m.privacy.on {
			last.setText(navScreenText(w, navTextLines))
		}
	}
	if strip := m.scrollStripRanks(); len(strip) > 0 {
		stripRank := func(p navPane) int {
			if r, ok := strip[p.ID]; ok {
				return r
			}
			return len(strip)
		}
		sort.SliceStable(s.Panes, func(a, b int) bool {
			if s.Panes[a].Workspace != s.Panes[b].Workspace {
				return s.Panes[a].Workspace < s.Panes[b].Workspace
			}
			return stripRank(s.Panes[a]) < stripRank(s.Panes[b])
		})
	}
	s.Count = len(s.Panes)
	return s
}

func (m *OS) navClientShell() string {
	preferred := ""
	if m.UserConfig != nil {
		preferred = m.UserConfig.Appearance.PreferredShell
	}
	shell, _ := config.ShellFor(preferred)
	return filepath.Base(shell)
}

func navScreenText(w *terminal.Window, n int) []string {
	if w == nil || w.Terminal == nil {
		return nil
	}
	w.RLockIO()
	defer w.RUnlockIO()
	width, height := w.Terminal.Width(), w.Terminal.Height()
	lines := make([]string, 0, height)
	var b strings.Builder
	ci, _ := w.Terminal.(cellIntoGrid)
	var scratch uv.Cell
	for y := range height {
		b.Reset()
		for x := range width {
			c := readGridCell(w.Terminal, ci, x, y, &scratch)
			switch {
			case c == nil:
				b.WriteByte(' ')
			case c.Content == "" && c.Width == 0:
			case c.Content == "":
				b.WriteByte(' ')
			default:
				b.WriteString(c.Content)
			}
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	return navLastLines(lines, n)
}

func navLastLines(lines []string, n int) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

func (m *OS) navigatorLoad() tea.Cmd {
	gen := m.navigator.gen
	build := m.DaemonClient.ClientVersion()
	attached := m.attachedMachine()
	byMachine := map[string][]navSession{}
	var order []string
	var jobs []navSession
	for _, s := range m.navigator.sessions {
		if s.Current || s.Note != "" {
			continue
		}
		machine := s.Host
		if machine == "" {
			machine = attached
		}
		if _, ok := byMachine[machine]; !ok {
			order = append(order, machine)
		}
		job := navSession{Host: s.Host, Name: s.Name}
		byMachine[machine] = append(byMachine[machine], job)
		jobs = append(jobs, job)
	}
	if len(jobs) == 0 {
		return func() tea.Msg { return NavigatorLoadedMsg{Gen: gen} }
	}
	ctx, cancel := context.WithTimeout(context.Background(), navLoadBudget)
	m.navigator.cancel = cancel
	hold := navHoldForTest()
	maxCaptures := navMaxCapturesInForce()
	if m.privacy.on {
		maxCaptures = 0
	}
	ink := navThemeInk()
	return func() tea.Msg {
		defer cancel()
		hold(ctx)
		var (
			mu       sync.Mutex
			done     = map[string]navSession{}
			captures atomic.Int64
			wg       sync.WaitGroup
		)
		publish := func(s navSession) {
			if ctx.Err() != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			done[s.key()] = s
		}
		take := func() bool { return captures.Add(1) <= int64(maxCaptures) }
		for _, machine := range order {
			wg.Go(func() {
				conn := navConn(ctx, machine, build)
				defer conn.Close()
				parser := newNavParser(ink)
				defer parser.Close()
				navLoadMachine(ctx, conn, byMachine[machine], parser, take, publish)
			})
		}
		finished := make(chan struct{})
		go func() { wg.Wait(); close(finished) }()
		select {
		case <-finished:
		case <-ctx.Done():
		}
		mu.Lock()
		defer mu.Unlock()
		out := make([]navSession, 0, len(jobs))
		for _, job := range jobs {
			if s, ok := done[job.key()]; ok {
				out = append(out, s)
				continue
			}
			out = append(out, navSession{Host: job.Host, Name: job.Name, Note: "Did not answer in time"})
		}
		return NavigatorLoadedMsg{Gen: gen, Sessions: out}
	}
}

func navCallTimeoutFor(ctx context.Context) time.Duration {
	t := navCallTimeout
	if d, ok := ctx.Deadline(); ok {
		t = min(t, time.Until(d))
	}
	return max(t, time.Millisecond)
}

func navHoldForTest() func(context.Context) {
	path := testknob.String("hold_nav")
	if path == "" {
		return func(context.Context) {}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return func(context.Context) {}
	}
	n := navHeldLoads.Add(1)
	if limit, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && n > int64(limit) {
		return func(context.Context) {}
	}
	return func(ctx context.Context) {
		for {
			if _, err := os.Stat(path); err != nil {
				return
			}
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
}

var navHeldLoads atomic.Int64

func navMaxCapturesInForce() int {
	if v, err := strconv.Atoi(testknob.String("nav_captures")); err == nil && v >= 0 {
		return v
	}
	return navMaxCaptures
}

var errNavUnreachable = errors.New("the machine did not answer")

func navConn(ctx context.Context, machine, build string) *daemonclient.Redialer {
	lost := false
	return &daemonclient.Redialer{Dial: func() (*session.VerbClient, error) {
		var c *session.VerbClient
		err := errNavUnreachable
		if !lost && ctx.Err() == nil {
			if machine == federation.LocalHostName {
				c, err = session.DialVerbClientAs(build)
			} else {
				c, _, err = session.DialVerbClientThroughHost(machine, build)
			}
		}
		if err != nil {
			lost = true
			return nil, errNavUnreachable
		}
		context.AfterFunc(ctx, func() { _ = c.Close() })
		return c, nil
	}}
}

func navLoadMachine(ctx context.Context, conn *daemonclient.Redialer, jobs []navSession, parser *navParser, take func() bool, publish func(navSession)) {
	asks := make([]map[string]any, len(jobs))
	for i, job := range jobs {
		asks[i] = map[string]any{"session": job.Name}
	}
	var loaded []*navSession
	conn.CallEach("list-windows", asks, navCallTimeoutFor(ctx), func(i int, raw json.RawMessage, err error) {
		s := navSession{Host: jobs[i].Host, Name: jobs[i].Name}
		switch {
		case errors.Is(err, errNavUnreachable):
			s.Note = "Could not reach this machine"
		case err != nil || !s.readWindows(raw):
			s.Note = "Could not read this session"
		default:
			loaded = append(loaded, &s)
			return
		}
		publish(s)
	})
	asks = asks[:0]
	for _, s := range loaded {
		asks = append(asks, map[string]any{"session": s.Name})
	}
	conn.CallEach("session-info", asks, navCallTimeoutFor(ctx), func(i int, raw json.RawMessage, err error) {
		if err == nil {
			loaded[i].readInfo(raw)
		}
	})
	type capture struct {
		of   *navSession
		pane *navPane
		last bool
	}
	var captures []capture
	asks = asks[:0]
	for _, s := range loaded {
		first := len(captures)
		for i := range s.Panes {
			if !take() {
				s.Panes[i].TextSkipped = true
				continue
			}
			captures = append(captures, capture{of: s, pane: &s.Panes[i]})
			asks = append(asks, map[string]any{
				"session": s.Name, "window": s.Panes[i].ID, "source": "recent", "lines": navTextLines, "styled": true,
			})
		}
		if len(captures) == first {
			publish(*s)
			continue
		}
		captures[len(captures)-1].last = true
	}
	conn.CallEach("capture-pane", asks, navCallTimeoutFor(ctx), func(i int, raw json.RawMessage, err error) {
		c := captures[i]
		var res struct {
			Content string `json:"content"`
		}
		if err == nil && jsonx.Unmarshal(raw, &res) == nil {
			text, styled := parser.parse(res.Content, navTextLines)
			c.pane.setText(text)
			c.pane.Styled = styled
		}
		if c.last {
			publish(*c.of)
		}
	})
}

func (s *navSession) readWindows(raw json.RawMessage) bool {
	var list struct {
		Focused string `json:"focused_window_id"`
		Shell   string `json:"shell"`
		Windows []struct {
			ID         string `json:"window_id"`
			Display    string `json:"display_name"`
			Title      string `json:"title"`
			Cwd        string `json:"cwd"`
			Command    string `json:"foreground_cmd"`
			Cmdline    string `json:"running_cmdline"`
			Workspace  int    `json:"workspace"`
			Scratch    bool   `json:"scratch"`
			AgentState string `json:"agent_state"`
			Harness    string `json:"agent_harness"`
			Host       string `json:"host"`
			Kind       string `json:"kind"`
			PTY        string `json:"pty_id"`
			Popup      bool   `json:"popup"`
		} `json:"windows"`
	}
	if jsonx.Unmarshal(raw, &list) != nil {
		return false
	}
	s.WorkspaceNames, s.Shell = map[int]string{}, list.Shell
	for _, w := range list.Windows {
		if w.Scratch {
			s.Scratch++
			continue
		}
		state := w.AgentState
		if state == "none" {
			state = ""
		}
		s.Panes = append(s.Panes, navPane{
			ID: w.ID, Name: w.Display, Title: w.Title, Cwd: w.Cwd, Command: w.Command, Cmdline: w.Cmdline,
			Workspace: w.Workspace, Focused: w.ID == list.Focused, AgentState: state, Harness: w.Harness,
			Stays: navStays(w.Host, w.Kind, w.PTY, w.Popup),
		})
	}
	s.Count = len(s.Panes)
	return true
}

func (s *navSession) readInfo(raw json.RawMessage) {
	var info struct {
		ID      string            `json:"session_id"`
		Names   map[string]string `json:"workspace_names"`
		Bound   int               `json:"num_workspaces"`
		Current int               `json:"current_workspace"`
	}
	if jsonx.Unmarshal(raw, &info) != nil {
		return
	}
	s.SessionID = info.ID
	s.Bound, s.Shown = info.Bound, info.Current
	for k, v := range info.Names {
		if n, err := strconv.Atoi(k); err == nil {
			s.WorkspaceNames[n] = v
		}
	}
}

// ApplyNavigatorLoaded merges a detail load into the tree. The cursor stays
// on the row it was on.
func (m *OS) ApplyNavigatorLoaded(msg NavigatorLoadedMsg) {
	nav := &m.navigator
	if !nav.open || msg.Gen != nav.gen {
		return
	}
	nav.loading = false
	before, had := m.navigatorSelectedKey()
	for _, loaded := range msg.Sessions {
		for i := range nav.sessions {
			s := &nav.sessions[i]
			if s.key() != loaded.key() {
				continue
			}
			title, note := s.Title, loaded.Note
			if note != "" && len(s.Panes) > 0 {
				s.Note = note
				break
			}
			if loaded.Host == "" {
				loaded.keepAgentMarks(s)
			}
			m.maskNavigatorPanes(&loaded)
			*s = loaded
			s.Title = title
			s.Note = note
			break
		}
	}
	m.navigatorRestore(before, had)
	m.MarkAllDirty()
}

func (m *OS) navRowKey(r navRow) string {
	s := &m.navigator.sessions[r.Session]
	switch r.Kind {
	case navRowWorkspace:
		return s.key() + "\x00ws" + strconv.Itoa(r.Workspace)
	case navRowPane:
		return s.key() + "\x00pane" + s.Panes[r.Pane].ID
	}
	return s.key()
}

func (m *OS) navigatorSelectedKey() (string, bool) {
	rows := m.navigatorRows()
	if m.navigator.list.Cursor < 0 || m.navigator.list.Cursor >= len(rows) {
		return "", false
	}
	return m.navRowKey(rows[m.navigator.list.Cursor]), true
}

func (m *OS) navigatorHasKey(key string) bool {
	for _, r := range m.navigatorRows() {
		if m.navRowKey(r) == key {
			return true
		}
	}
	return false
}

func (m *OS) navigatorSelectKey(key string) {
	first := -1
	for i, r := range m.navigatorRows() {
		if m.navRowKey(r) == key {
			m.navigator.list.Cursor = i
			return
		}
		s := &m.navigator.sessions[r.Session]
		if r.Kind == navRowPane && s.key() == key {
			if first < 0 || s.Panes[r.Pane].Focused {
				first = i
			}
		}
	}
	if first >= 0 {
		m.navigator.list.Cursor = first
	}
}

func (m *OS) navExpanded(key string, def bool) bool {
	if v, ok := m.navigator.expanded[key]; ok {
		return v
	}
	return def
}

func (m *OS) navigatorRows() []navRow {
	if m.navSearch() {
		return m.navigatorSearchRows()
	}
	var rows []navRow
	if m.navFlat() {
		for si := range m.navigator.sessions {
			s := &m.navigator.sessions[si]
			if len(s.Panes) == 0 {
				rows = append(rows, navRow{Kind: navRowSession, Session: si})
				continue
			}
			for _, ws := range s.workspaces() {
				for pi, p := range s.Panes {
					if p.Workspace == ws {
						rows = append(rows, navRow{Kind: navRowPane, Session: si, Workspace: ws, Pane: pi})
					}
				}
			}
		}
		return rows
	}
	for si := range m.navigator.sessions {
		s := &m.navigator.sessions[si]
		rows = append(rows, navRow{Kind: navRowSession, Session: si})
		if !m.navExpanded(s.key(), s.Current) {
			continue
		}
		for _, ws := range s.workspaces() {
			rows = append(rows, navRow{Kind: navRowWorkspace, Session: si, Workspace: ws})
			if !m.navExpanded(s.key()+"\x00ws"+strconv.Itoa(ws), true) {
				continue
			}
			for pi, p := range s.Panes {
				if p.Workspace == ws {
					rows = append(rows, navRow{Kind: navRowPane, Session: si, Workspace: ws, Pane: pi})
				}
			}
		}
	}
	return rows
}

func (m *OS) navigatorSearchRows() []navRow {
	q := strings.TrimSpace(m.navigator.list.Query.String())
	lq := strings.ToLower(q)
	type scored struct {
		row     navRow
		score   int
		literal bool
	}
	var hits []scored
	var mt fuzzy.Matcher
	for si := range m.navigator.sessions {
		s := &m.navigator.sessions[si]
		label := s.Title
		if s.Name != s.Title {
			label += " " + s.Name
		}
		if len(s.Panes) == 0 {
			fields := label + " " + s.Host
			if r, ok := mt.Find(q, fields); ok {
				hits = append(hits, scored{navRow{Kind: navRowSession, Session: si}, 2*r.Score + 1, strings.Contains(strings.ToLower(fields), lq)})
			}
			continue
		}
		for pi, p := range s.Panes {
			fields := strings.Join([]string{p.Name, p.Title, p.Command, p.Cwd, label, s.Host, s.WorkspaceNames[p.Workspace]}, " ")
			row := navRow{Kind: navRowPane, Session: si, Workspace: p.Workspace, Pane: pi}
			best, found, literal := 0, false, false
			if r, ok := mt.Find(q, fields); ok {
				best, found = 2*r.Score+1, true
				literal = strings.Contains(strings.ToLower(fields), lq)
			}
			for i := len(p.lower) - 1; i >= 0; i-- {
				line := p.lower[i]
				if !strings.Contains(line, lq) {
					continue
				}
				score := navRunScore(&mt, lq, line)
				if !literal || score > best {
					best, found, literal = score, true, true
					row.Snippet = strings.TrimSpace(p.Text[i])
				}
				break
			}
			if row.Snippet == "" {
				if snip, ok := m.navDeepSnippet(q, s, &s.Panes[pi]); ok {
					if score := navRunScore(&mt, lq, strings.ToLower(snip)); !literal || score > best {
						best, found, literal = score, true, true
						row.Snippet = snip
					}
				}
			}
			if found {
				hits = append(hits, scored{row, best, literal})
			}
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.literal != b.literal {
			return a.literal
		}
		return a.score > b.score
	})
	rows := make([]navRow, len(hits))
	for i, h := range hits {
		rows[i] = h.row
	}
	return rows
}

func navRunScore(mt *fuzzy.Matcher, lq, line string) int {
	score := 0
	for at := 0; at <= len(line)-len(lq); {
		k := strings.Index(line[at:], lq)
		if k < 0 {
			break
		}
		if r, ok := mt.FindRun(lq, line, at+k); ok {
			score = max(score, 2*r.Score)
		}
		_, size := utf8.DecodeRuneInString(line[at+k:])
		at += k + max(size, 1)
	}
	return score
}

func (m *OS) navSearch() bool { return strings.TrimSpace(m.navigator.list.Query.String()) != "" }

// NavigatorRowCount is how many rows the list has.
func (m *OS) NavigatorRowCount() int { return len(m.navigatorRows()) }

// NavigatorMove moves the cursor by delta rows.
func (m *OS) NavigatorMove(delta int) {
	n := m.NavigatorRowCount()
	if n == 0 {
		return
	}
	m.navigator.list.Move(delta, n, m.navigatorVisibleRows(), m.listWraps(), nil)
	m.navigatorQuietNotice()
	m.MarkAllDirty()
}

// NavigatorSelect puts the cursor on row i.
func (m *OS) NavigatorSelect(i int) {
	if i >= 0 && i < m.NavigatorRowCount() {
		m.navigator.list.Cursor = i
		m.navigatorQuietNotice()
		m.MarkAllDirty()
	}
}

// NavigatorFold opens (open true) or shuts the session or workspace row
// under the cursor. On a pane row, shutting goes to its workspace row, and on
// a shut row or a pane it does nothing more. It does nothing in a search.
func (m *OS) NavigatorFold(open bool) {
	if m.navFlat() {
		return
	}
	rows := m.navigatorRows()
	if m.navigator.list.Cursor < 0 || m.navigator.list.Cursor >= len(rows) {
		return
	}
	r := rows[m.navigator.list.Cursor]
	s := &m.navigator.sessions[r.Session]
	key := m.navRowKey(r)
	switch r.Kind {
	case navRowPane:
		if !open {
			m.navigatorSelectKey(s.key() + "\x00ws" + strconv.Itoa(r.Workspace))
		}
	case navRowWorkspace:
		if !open && !m.navExpanded(key, true) {
			m.navigatorSelectKey(s.key())
			break
		}
		m.navigator.expanded[key] = open
	case navRowSession:
		m.navigator.expanded[key] = open
	}
	m.MarkAllDirty()
}

// NavigatorToggle opens a shut row and shuts an open one.
func (m *OS) NavigatorToggle() {
	rows := m.navigatorRows()
	if m.navFlat() || m.navigator.list.Cursor < 0 || m.navigator.list.Cursor >= len(rows) {
		return
	}
	r := rows[m.navigator.list.Cursor]
	if r.Kind == navRowPane {
		return
	}
	def := r.Kind == navRowWorkspace || m.navigator.sessions[r.Session].Current
	key := m.navRowKey(r)
	m.navigator.expanded[key] = !m.navExpanded(key, def)
	m.MarkAllDirty()
}

// NavigatorSearch moves the keyboard to the search line, or back to the list.
func (m *OS) NavigatorSearch(on bool) {
	m.navigator.searching = on
	m.MarkAllDirty()
}

// NavigatorSetQuery changes the search. The cursor goes to the best match.
func (m *OS) NavigatorSetQuery(q string) {
	m.navigator.list.Query.Set(q)
	m.navigatorRefiltered()
}

// NavigatorType edits the search line with a key, the way every filter line
// takes one: the caret moves, word keys delete a word, ctrl+u clears. It
// reports whether the key was the line's.
func (m *OS) NavigatorType(key, text string) bool {
	changed, consumed := m.navigator.list.Query.Edit(key, text, textedit.LineOpts{AllowClear: true})
	if changed {
		m.navigatorRefiltered()
	} else if consumed {
		m.MarkAllDirty()
	}
	return consumed
}

// NavigatorPaste types s into the search line at its caret.
func (m *OS) NavigatorPaste(s string) {
	if m.navigator.list.Query.Insert(s) {
		m.navigatorRefiltered()
	}
}

func (m *OS) navigatorRefiltered() {
	m.navigatorDeepSchedule()
	m.navigator.list.Cursor, m.navigator.list.Scroll = 0, 0
	if !m.navSearch() {
		m.navigatorCursorToCurrent()
	}
	m.MarkAllDirty()
}

// NavigatorActivate goes to row i: a session row switches to the session, a
// workspace row to the workspace in it, and a pane row to the pane. The
// navigator closes first.
func (m *OS) NavigatorActivate(i int) {
	rows := m.navigatorRows()
	if i < 0 || i >= len(rows) {
		return
	}
	r := rows[i]
	s := m.navigator.sessions[r.Session]
	var paneID string
	var workspace int
	switch r.Kind {
	case navRowPane:
		paneID = s.Panes[r.Pane].ID
	case navRowWorkspace:
		workspace = r.Workspace
	}
	m.CloseNavigator()
	m.sidebarLeaveForJump()
	if !s.Current {
		if s.Host != "" && s.Host != m.attachedMachine() {
			m.openRemoteSessionAt(s.Host, s.Name, workspace, paneID)
			return
		}
		if !m.openSession(s.Host, s.Name) {
			return
		}
	}
	m.focusSwitchTarget(workspace, paneID)
}

// NavigatorClickFolds folds the session or workspace row i on a click, and
// reports whether it did. A pane row is not folded: a click goes to it.
func (m *OS) NavigatorClickFolds(i int) bool {
	rows := m.navigatorRows()
	if m.navFlat() || i < 0 || i >= len(rows) || rows[i].Kind == navRowPane {
		return false
	}
	m.navigator.list.Cursor = i
	m.NavigatorToggle()
	return true
}

// NavigatorQuickKey goes to the visible row that key names, as tmux's
// choose-tree does with its row numbers, and reports whether key is one.
func (m *OS) NavigatorQuickKey(key string) bool {
	i := navQuickRow(key)
	if i < 0 {
		return false
	}
	if m.navGrid() {
		n := m.NavigatorRowCount()
		count := m.gridSize(n).capacity()
		if i >= count {
			return true
		}
		m.navigator.list.Scroll = m.navigator.list.Cursor / count * count
	} else {
		visible := m.navigatorVisibleRows()
		m.navigator.list.Fit(len(m.navigatorRows()), visible)
		if i >= visible {
			return true
		}
	}
	if row := m.navigator.list.Scroll + i; row < len(m.navigatorRows()) {
		m.NavigatorActivate(row)
	}
	return true
}

// NavigatorActivateSelected goes to the row under the cursor.
func (m *OS) NavigatorActivateSelected() { m.NavigatorActivate(m.navigator.list.Cursor) }
