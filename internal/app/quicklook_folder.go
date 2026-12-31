package app

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const (
	quickLookDirColsMin = 60
	quickLookDirSizeW   = 9
	quickLookDirAgeW    = 4
	quickLookStatMax    = 256
)

type quickLookStat struct {
	size  int64
	mtime int64
	dir   bool
	known bool
}

type quickLookStatsMsg struct {
	res    *quickLookResult
	stats  map[string]quickLookStat
	failed bool
}

func (ql *quickLookState) quickLookOnFolder() bool {
	r := ql.res
	return ql.open && r != nil && r.kind == "dir" && r.target == ql.target && !ql.quickLookOffMain()
}

// QuickLookOnFolder reports whether quick look shows a folder's rows, so
// enter, h and l walk it.
func (m *OS) QuickLookOnFolder() bool { return m.quickLook.quickLookOnFolder() }

func (m *OS) quickLookWalk(t quickLookTarget, want string) tea.Cmd {
	ql := &m.quickLook
	m.quickLookStartWalk()
	t.source, ql.wantLine = false, 0
	cmd := m.quickLookShow(t)
	ql.inside = true
	ql.dirWant = want
	return cmd
}

func (m *OS) quickLookStartWalk() {
	ql := &m.quickLook
	if !ql.walked {
		ql.walkFrom, _ = m.quickLookCursorTarget()
	}
	ql.walked = true
}

// QuickLookOpenEntry opens the selected row of a folder in place.
func (m *OS) QuickLookOpenEntry() tea.Cmd {
	ql := &m.quickLook
	if !ql.quickLookOnFolder() || ql.dirSel < 0 || ql.dirSel >= len(ql.res.folder.Entries) {
		return nil
	}
	e := ql.res.folder.Entries[ql.dirSel]
	t := ql.target
	t.path, t.name, t.dir = filepath.Join(t.path, e.Name), e.Name, e.Dir
	return m.quickLookWalk(t, "")
}

// QuickLookParent shows the folder above what the panel shows, with the
// selection on the row of the folder or file just left. It reports false at
// the top of the file system.
func (m *OS) QuickLookParent() tea.Cmd {
	ql := &m.quickLook
	t := ql.target
	if !ql.open || t.path == "" || t.up || t.refuse != "" {
		return nil
	}
	parent := filepath.Dir(t.path)
	if parent == t.path {
		return nil
	}
	left := filepath.Base(t.path)
	t.path, t.name, t.dir = parent, filepath.Base(parent), true
	return m.quickLookWalk(t, left)
}

// QuickLookRevealInRail shows the folder on the panel in the rail's files
// section, with the rail's cursor on the selected row. The preview goes back
// to following the rail's cursor, which is on that row now.
func (m *OS) QuickLookRevealInRail() tea.Cmd {
	ql := &m.quickLook
	t := ql.target
	if !ql.open || t.path == "" || t.up || t.refuse != "" {
		return nil
	}
	dir, name := filepath.Dir(t.path), t.name
	if ql.quickLookOnFolder() {
		dir, name = t.path, ""
		if ql.dirSel >= 0 && ql.dirSel < len(ql.res.folder.Entries) {
			name = ql.res.folder.Entries[ql.dirSel].Name
		}
	}
	railHost := m.AttachedHost
	if w := m.windowByID(m.filesView.Origin); !ql.free && w != nil && w.Host != "" {
		railHost = w.Host
	}
	if railHost != t.host {
		m.ShowNotification("The sidebar uses a different machine. Open Files on the machine that shows the preview.", "info", m.Settings.NotificationDuration)
		return nil
	}
	if ql.free {
		if m.filesView.Host != "" || m.AttachedHost != "" || !m.OpenFileView(dir) {
			m.ShowNotification("The rail cannot show this folder now.", "info", m.Settings.NotificationDuration)
			return nil
		}
		m.followFileRow(name)
		m.CloseQuickLook()
		return nil
	}
	if !m.filesOn() {
		return nil
	}
	cmd := m.requestFileList(dir, m.filesView.Origin, true)
	m.followFileRow(name)
	m.quickLookStartWalk()
	ql.rejoin, ql.inside, ql.dirWant = true, false, ""
	if ql.quickLookOnFolder() && name != "" {
		e := ql.res.folder.Entries[ql.dirSel]
		t.path, t.name, t.dir = filepath.Join(dir, e.Name), e.Name, e.Dir
		return batchCmds(cmd, m.quickLookShow(t))
	}
	return cmd
}

func (ql *quickLookState) quickLookRejoin() {
	if ql.rejoin {
		ql.rejoin, ql.walked = false, false
	}
}

func (ql *quickLookState) quickLookSelect(n int) {
	last := len(ql.res.folder.Entries) - 1
	ql.dirSel = max(min(ql.dirSel+n, last), 0)
}

func (ql *quickLookState) quickLookDirPick(r *quickLookResult, rows int) {
	ql.dirSel = 0
	if ql.dirWant != "" {
		for i, e := range r.folder.Entries {
			if e.Name == ql.dirWant {
				ql.dirSel = i
				break
			}
		}
		ql.dirWant = ""
	}
	if ql.dirSel >= rows {
		ql.scroll = ql.dirSel - rows/2
	}
}

func (m *OS) drawQuickLookDir(c *ckCanvas, pal *chromekit.Palette, r *quickLookResult, top, rows, w int) {
	ql := &m.quickLook
	n := len(r.folder.Entries)
	ql.dirSel = max(min(ql.dirSel, n-1), 0)
	if ql.dirSel < ql.scroll {
		ql.scroll = ql.dirSel
	}
	if ql.dirSel >= ql.scroll+rows {
		ql.scroll = ql.dirSel - rows + 1
	}
	ql.scroll = max(min(ql.scroll, n-rows), 0)
	ql.dirTop, ql.dirRows = top, rows
	cols := w >= quickLookDirColsMin
	ql.dirCols = cols
	now := time.Now()
	for i := 0; i < rows && ql.scroll+i < n; i++ {
		at := ql.scroll + i
		e := r.folder.Entries[at]
		y := top + i
		right := w - 1
		if cols {
			right -= quickLookDirSizeW + quickLookDirAgeW + 2
		}
		st := sidebarRowState{Cursor: ql.inside && at == ql.dirSel}
		if st.Cursor {
			c.fill(0, y, w-1, 1, sidebarRowBg(st, pal))
		}
		c.draw(0, y, right, m.sidebarFileRow(fileRowSpec{Kind: sidebarRowFileEntry, Name: e.Name, Dir: e.Dir, Icon: e.Icon}, right, pal, st))
		if st, ok := ql.dirStats[e.Name]; cols && ok && st.known {
			if st.mtime > 0 {
				stamp := time.UnixMilli(st.mtime)
				age := now.Sub(stamp)
				step := time.Minute
				if age >= 24*time.Hour {
					step = 24 * time.Hour
				} else if age >= time.Hour {
					step = time.Hour
				}
				next := stamp.Add((max(age/step, 0) + 1) * step)
				if ql.dirExpires.IsZero() || next.Before(ql.dirExpires) {
					ql.dirExpires = next
				}
			}
			c.textR(w-1, y, ckSeg{t: agentElapsed("file", st.mtime*int64(time.Millisecond), now), fg: pal.FgMute})
			if !st.dir {
				c.textR(w-2-quickLookDirAgeW, y, ckSeg{t: units.Bytes(st.size), fg: pal.FgMute})
			}
		}
	}
}

func quickLookDirPlace(t quickLookTarget, w int) string {
	where := t.path
	if t.host == "" {
		where = shortenHome(where)
	}
	return truncPathLeft(where, max(w, 1))
}

func (m *OS) quickLookFolderClick(x, y int) (tea.Cmd, bool) {
	ql := &m.quickLook
	if !ql.quickLookOnFolder() {
		return nil, false
	}
	row := y - ql.box.Y0 - 1 - ql.dirTop
	if row < 0 || row >= ql.dirRows || x <= ql.box.X0 || x >= ql.box.X1-2 {
		return nil, false
	}
	at := ql.scroll + row
	if at >= len(ql.res.folder.Entries) {
		return nil, false
	}
	if ql.inside && at == ql.dirSel {
		return m.QuickLookOpenEntry(), true
	}
	ql.dirSel, ql.inside = at, true
	return nil, true
}

func (m *OS) quickLookDirStatsRead() tea.Cmd {
	ql := &m.quickLook
	if !ql.quickLookOnFolder() {
		return nil
	}
	r := ql.res
	if ql.dirStatsFor != r {
		ql.dirStats, ql.dirStatsFor, ql.dirStatFailed = nil, r, false
	}
	if ql.dirStatOut {
		return nil
	}
	innerW, bodyH := m.quickLookSize()
	if ql.dirStatFailed || innerW < quickLookDirColsMin {
		return nil
	}
	from := max(ql.scroll, 0)
	to := min(from+2*bodyH, len(r.folder.Entries))
	var names []string
	for _, e := range r.folder.Entries[from:to] {
		if _, ok := ql.dirStats[e.Name]; !ok {
			names = append(names, e.Name)
		}
		if len(names) == quickLookStatMax {
			break
		}
	}
	if len(names) == 0 {
		return nil
	}
	ql.dirStatOut = true
	t := r.target
	var call func(host, verb string, params map[string]any) (json.RawMessage, error)
	if !m.quickLookHere(t) {
		call = m.verbOnHostCaller()
	}
	return func() tea.Msg {
		if call == nil {
			return quickLookStatsOf(r, names, session.StatNames(t.path, names, nil))
		}
		raw, err := call(t.host, "file-stat", map[string]any{"path": t.path, "names": names})
		var reply struct {
			Infos []session.FileInfo `json:"infos"`
		}
		if err != nil || jsonx.Unmarshal(raw, &reply) != nil || reply.Infos == nil {
			return quickLookStatsMsg{res: r, failed: true}
		}
		return quickLookStatsOf(r, names, reply.Infos)
	}
}

func quickLookStatsOf(r *quickLookResult, names []string, infos []session.FileInfo) quickLookStatsMsg {
	out := make(map[string]quickLookStat, len(names))
	for _, name := range names {
		out[name] = quickLookStat{}
	}
	for _, in := range infos {
		out[in.Name] = quickLookStat{size: in.Size, mtime: in.MTime, dir: in.Kind == "dir" || in.LinkKind == "dir", known: true}
	}
	return quickLookStatsMsg{res: r, stats: out}
}

func (m *OS) applyQuickLookStats(msg quickLookStatsMsg) {
	ql := &m.quickLook
	ql.dirStatOut = false
	if ql.dirStatsFor != msg.res {
		return
	}
	if msg.failed {
		ql.dirStatFailed = true
		return
	}
	if ql.dirStats == nil {
		ql.dirStats = make(map[string]quickLookStat, len(msg.stats))
	}
	maps.Copy(ql.dirStats, msg.stats)
	ql.dirStatsGen++
}
