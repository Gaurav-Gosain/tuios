package app

import (
	"path/filepath"
	"sort"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
)

type projectsView struct {
	repos, prior map[string]string
	refresh      time.Time
	want, asking map[string]bool
	gen          uint64
}

const projectsRepoMax = 512

// ProjectReposMsg carries the repositories of folders back from the
// goroutine that read them.
type ProjectReposMsg struct {
	Repos map[string]string
}

type projectRow struct {
	Header    bool
	Key       string
	Title     string
	Count     int
	Collapsed bool
	State     string
	DoneSeen  bool
	Subagents int
	Pane      sidebarTerminalEntry
}

func (m *OS) projectsSectionEnabled() bool {
	if !m.Settings.SidebarEnabled && !m.sidebarDrawing {
		return false
	}
	if !sidebarLayoutHas(sidebarSectionProjects, &m.Settings) {
		return false
	}
	w := m.GetSidebarWidth()
	return w > 0 && sidebarVariant(w) != sidebarVariantGlyph
}

func (m *OS) projectRepoOf(dir string) string {
	if dir == "" {
		return ""
	}
	if root, ok := m.projects.repos[dir]; ok {
		return root
	}
	if !m.projects.asking[dir] {
		if m.projects.want == nil {
			m.projects.want = make(map[string]bool, 1)
		}
		m.projects.want[dir] = true
	}
	return m.projects.prior[dir]
}

// ProjectsSyncCmd reads the repositories of the folders the last draw asked
// for. It answers nil, allocating nothing, when there are none, which is
// every message once each pane's folder is known.
func (m *OS) ProjectsSyncCmd() tea.Cmd {
	if len(m.projects.repos) > 0 && !m.now().Before(m.projects.refresh) {
		m.projects.prior, m.projects.repos = m.projects.repos, nil
		m.projects.gen++
	}
	if len(m.projects.want) == 0 {
		return nil
	}
	if m.projects.asking == nil {
		m.projects.asking = make(map[string]bool, len(m.projects.want))
	}
	dirs := make([]string, 0, len(m.projects.want))
	for dir := range m.projects.want {
		dirs = append(dirs, dir)
		m.projects.asking[dir] = true
	}
	clear(m.projects.want)
	return func() tea.Msg {
		out := make(map[string]string, len(dirs))
		for _, dir := range dirs {
			repo := gitstate.Find(dir)
			out[dir] = firstNonEmptyStr(repo.Main, repo.Root)
		}
		return ProjectReposMsg{Repos: out}
	}
}

// ApplyProjectRepos takes the repositories a read found.
func (m *OS) ApplyProjectRepos(msg ProjectReposMsg) {
	if m.projects.repos == nil || len(m.projects.repos)+len(msg.Repos) > projectsRepoMax {
		m.projects.repos = make(map[string]string, len(msg.Repos))
		m.projects.refresh = m.now().Add(30 * time.Second)
	}
	for dir, root := range msg.Repos {
		m.projects.repos[dir] = root
		delete(m.projects.asking, dir)
	}
	m.projects.gen++
}

// SidebarProjectCollapsed reports whether a project is folded shut.
func (m *OS) SidebarProjectCollapsed(key string) bool {
	return m.SidebarCollapsedProjects[key]
}

// SidebarToggleProjectCollapsed folds a project shut, or opens it again, and
// remembers which it is.
func (m *OS) SidebarToggleProjectCollapsed(key string) {
	if key == "" {
		return
	}
	if m.SidebarCollapsedProjects[key] {
		delete(m.SidebarCollapsedProjects, key)
	} else {
		if m.SidebarCollapsedProjects == nil {
			m.SidebarCollapsedProjects = make(map[string]bool, 1)
		}
		m.SidebarCollapsedProjects[key] = true
	}
	m.projects.gen++
	m.saveSidebarState()
}

func (m *OS) sidebarProjectRows(sessions []sessiontree.Node) []projectRow {
	if !m.projectsSectionEnabled() {
		return nil
	}
	type project struct {
		key, title string
		panes      []sidebarTerminalEntry
	}
	var list []*project
	index := map[string]*project{}
	current := m.sidebarCurrentSessionID()
	for _, s := range sessions {
		if s.Kind != sessiontree.KindSession {
			continue
		}
		host := s.Host
		if host == "" {
			host = m.AttachedHost
		}
		sessionRoot := ""
		if s.Worktree != nil {
			sessionRoot = s.Worktree.RepoRoot
		}
		for _, win := range s.Children {
			root := sessionRoot
			if host == "" && win.Host == "" && win.Cwd != "" {
				root = m.projectRepoOf(win.Cwd)
			}
			if root == "" {
				continue
			}
			key := host + "\x00" + root
			p := index[key]
			if p == nil {
				p = &project{key: key, title: printableTitle(filepath.Base(root))}
				index[key] = p
				list = append(list, p)
			}
			e := sidebarTerminalEntry{
				SessionID:   s.ID,
				WindowID:    win.ID,
				Title:       win.Title,
				State:       win.AgentState,
				DoneSeen:    win.DoneSeen,
				Subagents:   win.Subagents,
				Quiet:       win.Quiet,
				Focused:     s.IsCurrent && win.IsCurrent,
				Host:        win.Host,
				Recording:   win.Recording,
				WindowIndex: -1,
			}
			if s.IsCurrent {
				e.WindowIndex = m.windowIndexByID(win.ID)
			}
			if s.ID != current {
				e.Tag = overlay.Truncate(printableTitle(firstNonEmptyStr(s.Title, s.ID)), sidebarWorkspaceTagMax)
			}
			p.panes = append(p.panes, e)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].title != list[j].title {
			return list[i].title < list[j].title
		}
		return list[i].key < list[j].key
	})
	rows := make([]projectRow, 0, len(list)*2)
	for _, p := range list {
		head := projectRow{Header: true, Key: p.key, Title: p.title, Count: len(p.panes),
			Collapsed: m.SidebarProjectCollapsed(p.key)}
		for _, e := range p.panes {
			if sidebarAgentPriority(e.State, e.DoneSeen) > sidebarAgentPriority(head.State, head.DoneSeen) {
				head.State, head.DoneSeen, head.Subagents = e.State, e.DoneSeen, e.Subagents
			}
		}
		rows = append(rows, head)
		if head.Collapsed {
			continue
		}
		for _, e := range p.panes {
			rows = append(rows, projectRow{Key: p.key, Pane: e})
		}
	}
	return rows
}

func (m *OS) sidebarProjectRow(r projectRow, cw int, pal *chromekit.Palette, st sidebarRowState) string {
	rowBg := sidebarRowBg(st, pal)
	state := ""
	if r.Collapsed {
		state = r.State
	}
	right, rightW := "", 0
	if r.Collapsed && r.Count > 0 {
		count := strconv.Itoa(r.Count)
		right = sidebarPaint(rowBg, pal.FgMute, count)
		rightW = lipgloss.Width(count)
	}
	glyph := sidebarQuietDot(rowBg, pal, &m.Settings)
	if agentStateIndicator(state) != "" {
		glyph = sidebarGlyph(state, r.DoneSeen, r.Subagents, rowBg, pal, &m.Settings)
	}
	fg := pal.FgDim
	if st.lit() {
		fg = pal.Fg
	}
	nameW := max(sidebarNameAvailIn(cw, rightW, 0)-sidebarFoldCells, 1)
	name := sidebarPaintBold(rowBg, fg, sidebarAttention(state), overlay.Truncate(r.Title, nameW))
	gutter := sidebarGutter(false, state, rowBg, pal, &m.Settings)
	fold := m.sidebarFoldMark(r.Collapsed, false, rowBg, pal)
	return sidebarComposeFoldRow(0, gutter, glyph, name, right, fold, cw, rowBg)
}
