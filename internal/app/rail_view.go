package app

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
)

const railViewRefresh = time.Second

type railStandaloneFrame struct {
	width, height int
}

type railViewListed struct{}

type railViewTick struct{}

type railViewPicked struct{ err error }

// RailPick is what tuios rail-view does with the pane on a row that was
// clicked: session is the session name and window the pane id.
type RailPick func(session, window string) error

type railView struct {
	m      *OS
	client *session.TUIClient
	pick   RailPick
	w, h   int
	lines  []string
	hits   []sidebarRowHit
	shown  sessiontree.Tree
	note   string
}

// NewRailView returns the model of tuios rail-view: the tuios rail alone,
// drawn at the full size of the terminal from the sessions client lists. The
// client is connected and not attached, so the rail-view is no client of any
// session. A click on a pane or agent row calls pick with that pane.
func NewRailView(m *OS, client *session.TUIClient, pick RailPick) tea.Model {
	return &railView{m: m, client: client, pick: pick}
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
		v.draw()
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			return v, v.click(msg.X, msg.Y)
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
	sessionName, window, ok := v.paneAt(x, y)
	if !ok || v.pick == nil {
		return nil
	}
	pick := v.pick
	return func() tea.Msg { return railViewPicked{err: pick(sessionName, window)} }
}

func (v *railView) paneAt(x, y int) (string, string, bool) {
	for _, h := range v.hits {
		if !h.Contains(x, y) || h.Control {
			continue
		}
		switch h.Kind {
		case sidebarRowWindow, sidebarRowAgent:
			if h.WindowID != "" {
				return h.SessionID, h.WindowID, true
			}
		case sidebarRowSession:
			if w := v.sessionPane(h.SessionID); w != "" {
				return h.SessionID, w, true
			}
		}
	}
	return "", "", false
}

func (v *railView) draw() {
	rows := v.h
	if v.note != "" {
		rows--
	}
	v.shown = v.tree()
	v.lines, v.hits = v.m.RailFrame(v.shown, v.w, rows)
}

func (v *railView) sessionPane(name string) string {
	for _, s := range v.shown.Sessions {
		if s.ID != name || len(s.Children) == 0 {
			continue
		}
		for _, w := range s.Children {
			if w.AgentState == "needs_input" || w.AgentState == "blocked" {
				return w.ID
			}
		}
		return s.Children[0].ID
	}
	return ""
}

func (v *railView) tree() sessiontree.Tree {
	names := v.client.AvailableSessionNames()
	inputs := make([]sessiontree.SessionInput, 0, len(names))
	for _, name := range names {
		inputs = append(inputs, v.m.foreignSessionInput(v.client, name))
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
