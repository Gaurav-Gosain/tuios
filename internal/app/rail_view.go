package app

import (
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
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

type railViewSync struct{}

// RailViewSession is the session rail-view selects first when it exists:
// the session that Rex backend blocks put their panes in.
const RailViewSession = "rex"

// RailOptions are what tuios rail-view adds to the rail. Host shows the
// panes, sessions, files, mail and links of the rows, nil outside a program
// that can show them. Key runs a key as the tuios rail runs it while it has
// the keyboard.
type RailOptions struct {
	Host RailHost
	Key  func(tea.KeyPressMsg, *OS) tea.Cmd
	// Fit is called once, at the first size, with the rail width of the
	// config and the width rail-view has, so the program it runs in can
	// make them the same.
	Fit func(want, have int)
}

type railView struct {
	m      *OS
	client *session.TUIClient
	opt    RailOptions
	w, h   int
	lines  []string
	hits   []sidebarRowHit
	shown  sessiontree.Tree
	note   string
	focus  RailFocus
	placed bool

	tickPending bool
}

// NewRailView returns the model of tuios rail-view: the tuios rail alone,
// drawn at the full size of the terminal from the sessions client lists, with
// the sections, keys and look of the user's config. The client is connected
// and not attached, so the rail-view is no client of any session. One
// session is selected, and the terminals section lists its panes. A row the
// tuios client would act on goes to opt.Host.
func NewRailView(m *OS, client *session.TUIClient, opt RailOptions) tea.Model {
	m.Settings.SidebarEnabled = true
	m.Settings.SidebarFolderClick = config.SidebarFolderClickNavigate
	m.railHost = opt.Host
	if m.railHost == nil {
		m.railHost = railNoHost{}
	}
	return &railView{m: m, client: client, opt: opt}
}

type railNoHost struct{}

func (railNoHost) err() error { return errRailViewOutsideRex }

func (h railNoHost) ShowPane(string, string, string) error           { return h.err() }
func (h railNoHost) ShowSession(string, string) error                { return nil }
func (h railNoHost) NewPane(string) error                            { return h.err() }
func (h railNoHost) NewRemoteSession(string, string) error           { return h.err() }
func (h railNoHost) OpenFile(string, string, string, []string) error { return h.err() }
func (h railNoHost) OpenMail(string, string) error                   { return h.err() }
func (h railNoHost) Answer(string, string) error                     { return h.err() }
func (h railNoHost) OpenURL(string) error                            { return h.err() }

func (v *railView) Init() tea.Cmd {
	v.m.federationPolling = true
	return batchCmds(v.list(), v.m.refreshFederationCmd(false))
}

func (v *railView) list() tea.Cmd {
	client := v.client
	return func() tea.Msg {
		_, _ = client.RefreshSessionList()
		return railViewListed{}
	}
}

func (v *railView) nextRefresh() tea.Cmd {
	if v.tickPending {
		return nil
	}
	v.tickPending = true
	return tea.Tick(railViewRefresh, func(time.Time) tea.Msg { return railViewTick{} })
}

func (v *railView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m := v.m
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		first := v.w == 0
		v.w, v.h = msg.Width, msg.Height
		v.frame()
		cmd = v.sync()
		if fit := v.opt.Fit; first && fit != nil {
			want, have := m.sidebarWidthPreference(), v.w
			if want > 0 && want != have {
				cmd = batchCmds(cmd, func() tea.Msg { fit(want, have); return nil })
			}
		}
	case railViewListed:
		v.draw()
		return v, batchCmds(v.sync(), v.nextRefresh())
	case railViewTick:
		v.tickPending = false
		return v, v.list()
	case railHostDone:
		v.note = ""
		if msg.err != nil {
			v.note = msg.err.Error()
		}
		cmd = v.list()
	case railSessionMade:
		if msg.err != nil {
			v.note = msg.err.Error()
			break
		}
		m.railHostShowSession("", msg.name)
		cmd = v.list()
	case RailFocus:
		v.focus = msg
		m.railFilesDir = msg.Dir
		cmd = v.sync()
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			v.click(msg.X, msg.Y)
		}
	case tea.MouseWheelMsg:
		if msg.Button == tea.MouseWheelUp || msg.Button == tea.MouseWheelDown {
			m.RailWheel(msg.Y, msg.Button == tea.MouseWheelUp)
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return v, m.QuitCmd()
		}
		v.note = ""
		if v.opt.Key != nil {
			v.draw()
			cmd = v.opt.Key(msg, m)
		}
	case tea.MouseMsg, railViewSync:
	default:
		cmd = v.forward(msg)
	}
	if !m.SidebarFocused {
		m.EnterSidebarFocus()
	}
	if m.railNote != "" {
		v.note, m.railNote = m.railNote, ""
	}
	v.draw()
	if !v.placed && len(m.SidebarNav) > 0 {
		v.placed = true
		m.sidebarSetCursor(m.sidebarCurrentSessionNavIndex())
		v.draw()
	}
	return v, batchCmds(cmd, m.TakeSidebarCmd())
}

func (v *railView) forward(msg tea.Msg) tea.Cmd {
	_, cmd := v.m.Update(msg)
	return cmd
}

func (v *railView) sync() tea.Cmd { return v.forward(railViewSync{}) }

func (v *railView) frame() {
	rows := v.h
	if v.note != "" {
		rows--
	}
	if v.w <= 1 || rows <= 0 {
		v.m.railStandalone = nil
		return
	}
	v.m.railStandalone = &railStandaloneFrame{width: v.w, height: rows}
}

func (v *railView) click(x, y int) {
	h, ok := v.hitAt(x, y)
	if !ok {
		return
	}
	v.note = ""
	m := v.m
	m.sidebarSetCursorToHit(h)
	switch h.Kind {
	case sidebarRowGlobalNew:
		m.SidebarNewGlobalSession()
	case sidebarRowCustomLink:
		m.queueSidebarCmd(m.OpenLink(h.WindowID))
	case sidebarRowRailPaneStart:
	case sidebarRowFileEntry:
		m.fileRowClick(h, false)
	default:
		m.sidebarActivateRow(h)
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

func (v *railView) draw() {
	v.frame()
	if v.m.railStandalone == nil {
		v.lines, v.hits = nil, nil
		return
	}
	v.shown = v.tree()
	if v.selectSession() {
		v.shown = v.tree()
	}
	v.lines, v.hits = v.m.RailFrame(v.shown)
}

func (v *railView) selectSession() bool {
	first, backend := "", false
	for _, s := range v.shown.Sessions {
		if isRemoteNode(s) || s.Kind != sessiontree.KindSession {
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
	if first == v.m.railViewSession {
		return false
	}
	v.m.railViewSession = first
	return true
}

func (v *railView) tree() sessiontree.Tree {
	m := v.m
	names := v.client.AvailableSessionNames()
	inputs := make([]sessiontree.SessionInput, 0, len(names))
	for _, name := range names {
		in := m.foreignSessionInput(v.client, name)
		in.IsCurrent = name == m.railViewSession
		for i := range in.Windows {
			in.Windows[i].Focused = name == v.focus.Session && in.Windows[i].ID == v.focus.Window
		}
		inputs = append(inputs, in)
	}
	inputs = orderByKey(inputs, func(s sessiontree.SessionInput) string { return s.Name },
		m.sidebarSessionOrderFor(m.attachedMachine()))
	return m.withHostGroups(sessiontree.Build(inputs))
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

// RailFrame draws the tuios rail for tree in the standalone frame of
// rail-view, with no panes beside it, and returns its rows and the rows a
// click can hit. The rail draws as it does in the tuios client: the same
// rows, glyphs and colours.
func (m *OS) RailFrame(tree sessiontree.Tree) ([]string, []sidebarRowHit) {
	m.railNow = railTimeNow()
	defer func() { m.railNow = time.Time{} }()
	lines, _ := m.sidebarPanelLinesForTree(tree)
	return lines, append([]sidebarRowHit(nil), m.SidebarHits...)
}
