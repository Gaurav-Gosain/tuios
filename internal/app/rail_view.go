package app

import (
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
)

const railViewRefresh = time.Second

var errRailViewOutsideRex = errors.New("a click shows a pane only in Rex")

type railStandaloneFrame struct {
	width, height int
}

type railViewListed struct{}

type railViewTick struct{}

type railViewPicked struct {
	err     error
	session string
}

// RailPick is what tuios rail-view does with the pane on a row that was
// clicked: session is the session name and window the pane id.
type RailPick func(session, window string) error

// RailActions are what tuios rail-view does outside the rail. Pick shows a
// pane, NewPane opens a pane in a session and returns its id, and
// NewSession makes a session with the name given. A nil action leaves its
// row inert, with a note that says so.
type RailActions struct {
	Pick       RailPick
	NewPane    func(session string) (string, error)
	NewSession func(name string) error
}

// RailViewSession is the session rail-view selects first when it exists:
// the session that Rex backend blocks put their panes in.
const RailViewSession = "rex"

type railView struct {
	m      *OS
	client *session.TUIClient
	act    RailActions
	w, h   int
	lines  []string
	hits   []sidebarRowHit
	shown  sessiontree.Tree
	note   string
}

// NewRailView returns the model of tuios rail-view: the tuios rail alone,
// drawn at the full size of the terminal from the sessions client lists. The
// client is connected and not attached, so the rail-view is no client of any
// session. One session is selected, and the terminals section lists its
// panes. A click on a session row selects it. A click on a pane or agent row
// calls act.Pick with that pane.
func NewRailView(m *OS, client *session.TUIClient, act RailActions) tea.Model {
	return &railView{m: m, client: client, act: act}
}

func (v *railView) Init() tea.Cmd { return v.list() }

func (v *railView) list() tea.Cmd {
	client := v.client
	return func() tea.Msg {
		_, _ = client.RefreshSessionList()
		return railViewListed{}
	}
}

func (v *railView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		v.w, v.h = msg.Width, msg.Height
		v.draw()
	case railViewListed:
		v.draw()
		return v, tea.Tick(railViewRefresh, func(time.Time) tea.Msg { return railViewTick{} })
	case railViewTick:
		return v, v.list()
	case railViewPicked:
		v.note = ""
		if msg.err != nil {
			v.note = msg.err.Error()
		}
		if msg.session != "" {
			v.m.railViewSession = msg.session
		}
		v.draw()
		if msg.session != "" {
			return v, v.list()
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			return v, v.click(msg.X, msg.Y)
		}
	case tea.MouseWheelMsg:
		if msg.Button == tea.MouseWheelUp || msg.Button == tea.MouseWheelDown {
			v.m.RailWheel(msg.Y, msg.Button == tea.MouseWheelUp)
			v.draw()
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return v, v.m.QuitCmd()
		}
	}
	return v, nil
}

func (v *railView) click(x, y int) tea.Cmd {
	h, ok := v.hitAt(x, y)
	if !ok {
		return nil
	}
	v.note = ""
	m := v.m
	switch h.Kind {
	case sidebarRowProject:
		m.SidebarToggleProjectCollapsed(h.WindowID)
	case sidebarRowWindow, sidebarRowAgent, sidebarRowProjectPane:
		if h.WindowID == "" {
			return nil
		}
		return v.run(func() (string, error) { return "", v.pick(h.SessionID, h.WindowID) })
	case sidebarRowSession:
		m.railViewSession = h.SessionID
	case sidebarRowAgentFilter:
		m.SidebarCycleAgentsFilter()
	case sidebarRowAgentSort:
		m.SidebarCycleAgentsSort()
	case sidebarRowAgentFold:
		m.SidebarUnfoldAgents()
	case sidebarRowSubagentToggle:
		m.SidebarToggleSubagents(h.SessionID, h.WindowID)
	case sidebarRowAgentKin:
		m.SidebarToggleKin(h.SessionID, h.WindowID)
	case sidebarRowNewWindow:
		target := h.SessionID
		if target == "" {
			target = m.railViewSession
		}
		if v.act.NewPane == nil || target == "" {
			v.note = "Open tuios to make a pane."
			break
		}
		return v.run(func() (string, error) {
			id, err := v.act.NewPane(target)
			if err != nil {
				return "", err
			}
			return "", v.pick(target, id)
		})
	case sidebarRowNewSession, sidebarRowGlobalNew:
		if v.act.NewSession == nil {
			v.note = "Open tuios to make a session."
			break
		}
		name := m.nextSessionName()
		return v.run(func() (string, error) { return name, v.act.NewSession(name) })
	case sidebarRowAgentMail:
		v.note = "Open tuios to read mail."
	default:
		return nil
	}
	v.draw()
	return nil
}

func (v *railView) pick(sessionName, window string) error {
	if v.act.Pick == nil {
		return errRailViewOutsideRex
	}
	return v.act.Pick(sessionName, window)
}

func (v *railView) run(f func() (string, error)) tea.Cmd {
	return func() tea.Msg {
		name, err := f()
		return railViewPicked{err: err, session: name}
	}
}

func (v *railView) hitAt(x, y int) (sidebarRowHit, bool) {
	for _, controls := range [2]bool{true, false} {
		for _, h := range v.hits {
			if h.Control == controls && h.Contains(x, y) {
				return h, true
			}
		}
	}
	return sidebarRowHit{}, false
}

func (v *railView) rows() int {
	if v.note != "" {
		return v.h - 1
	}
	return v.h
}

func (v *railView) draw() {
	v.shown = v.tree()
	if v.selectSession() {
		v.shown = v.tree()
	}
	v.lines, v.hits = v.m.RailFrame(v.shown, v.w, v.rows())
}

func (v *railView) selectSession() bool {
	first, backend := "", false
	for _, s := range v.shown.Sessions {
		if isRemoteNode(s) {
			continue
		}
		if s.ID == v.m.railViewSession {
			return false
		}
		if first == "" {
			first = s.ID
		}
		backend = backend || s.ID == RailViewSession
	}
	if backend {
		first = RailViewSession
	}
	v.m.railViewSession = first
	return true
}

func (v *railView) tree() sessiontree.Tree {
	names := v.client.AvailableSessionNames()
	inputs := make([]sessiontree.SessionInput, 0, len(names))
	for _, name := range names {
		in := v.m.foreignSessionInput(v.client, name)
		in.IsCurrent = name == v.m.railViewSession
		inputs = append(inputs, in)
	}
	return sessiontree.Build(inputs)
}

func (v *railView) View() tea.View {
	text := strings.Join(v.lines, "\n")
	if v.note != "" {
		text += "\n" + sidebarFit(v.note, v.w, nil)
	}
	view := tea.NewView(text)
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

// RailWheel scrolls the section of the rail-view on row y, as the last
// RailFrame drew it.
func (m *OS) RailWheel(y int, up bool) {
	m.scrollSectionAt(y, up)
}

// RailFrame draws the tuios rail for tree at width by height cells, with no
// panes beside it, and returns its rows and the rows a click can hit. The rail
// draws as it does in the tuios client: the same rows, glyphs and colours.
func (m *OS) RailFrame(tree sessiontree.Tree, width, height int) ([]string, []sidebarRowHit) {
	if width <= 1 || height <= 0 {
		return nil, nil
	}
	prev := m.railStandalone
	m.railStandalone = &railStandaloneFrame{width: width, height: height}
	defer func() { m.railStandalone = prev }()
	m.railNow = railTimeNow()
	defer func() { m.railNow = time.Time{} }()
	lines, _ := m.sidebarPanelLinesForTree(tree)
	return lines, append([]sidebarRowHit(nil), m.SidebarHits...)
}
