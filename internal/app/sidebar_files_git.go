package app

import (
	"bytes"
	"context"
	"image/color"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const railGitGap = 250 * time.Millisecond

const railGitTimeout = 3 * time.Second

const railGitMaxOut = 4 << 20

const railGitMaxMarks = 20000

type railGitWatchSnap struct {
	ok      bool
	root    string
	dir     string
	treeOn  bool
	treeGen uint64
	treeLen int
}

type railGitState struct {
	dir, root             string
	marks                 map[string]string
	dirs                  map[string]bool
	untracked             []string
	gen, seq              uint64
	reading, again, stale bool
	started, lastEnd      time.Time
	lastTook              time.Duration
	key                   string
	on                    bool
	lgen                  uint64
	fg                    string
	watchSnap             railGitWatchSnap
}

type railGitMsg struct {
	seq   uint64
	dir   string
	root  string
	marks map[string]string
	unt   []string
}

type railGitGoMsg struct{ seq uint64 }

type railGitReadyMsg struct {
	gen uint64
	key string
	ok  bool
}

type railGitChangedMsg struct{ gen uint64 }

func (m *OS) railGitWanted(shown bool) bool {
	v := &m.filesView
	return shown && m.Settings.SidebarFilesGitStatus && m.AttachedHost == "" &&
		v.Host == "" && v.Elsewhere == "" && v.Err == "" && v.Dir != "" && !m.learnFiles()
}

// RailGitSyncCmd is the one place the marks decide they need a read. Update
// calls it once per message, after the files sync. It answers nil, after a
// few comparisons, on an idle client.
func (m *OS) RailGitSyncCmd(shown bool) tea.Cmd {
	g := &m.railGit
	if !m.railGitWanted(shown) {
		if g.dir != "" || g.on || g.key != "" {
			m.railGitStop()
		}
		return nil
	}
	dir := m.filesView.Dir
	if dir != g.dir {
		g.dir, g.root = dir, ""
		g.marks, g.dirs, g.untracked = nil, nil, nil
		g.reading, g.again, g.stale = false, false, false
		g.lastEnd, g.lastTook = time.Time{}, 0
		g.seq++
		g.gen++
		return batchCmds(m.railGitRead(), m.railGitWatch())
	}
	if m.railGitCommandEnded() {
		g.stale = true
	}
	var cmds []tea.Cmd
	if g.stale && !g.reading {
		g.stale = false
		cmds = append(cmds, m.railGitRead())
	}
	if w := m.railGitWatch(); w != nil {
		cmds = append(cmds, w)
	}
	if len(cmds) == 0 {
		return nil
	}
	return batchCmds(cmds...)
}

func (m *OS) railGitCommandEnded() bool {
	g := &m.railGit
	fg := ""
	if w := m.fileViewOriginWindow(); w != nil {
		fg = w.ForegroundCmd
	}
	ended := g.fg != "" && fg == ""
	g.fg = fg
	return ended
}

func (m *OS) railGitRead() tea.Cmd {
	g := &m.railGit
	if g.reading {
		g.again = true
		return nil
	}
	seq := g.seq
	wait := max(railGitGap, reviewLiveCostShare*g.lastTook)
	if until := time.Until(g.lastEnd.Add(wait)); !g.lastEnd.IsZero() && until > 0 {
		g.reading = true
		return tea.Tick(until, func(time.Time) tea.Msg { return railGitGoMsg{seq: seq} })
	}
	g.reading, g.again, g.started = true, false, time.Now()
	dir := g.dir
	return func() tea.Msg {
		root, marks, unt := readRailGit(dir)
		return railGitMsg{seq: seq, dir: dir, root: root, marks: marks, unt: unt}
	}
}

func (m *OS) applyRailGitGo(msg railGitGoMsg) tea.Cmd {
	g := &m.railGit
	if msg.seq != g.seq || !g.reading {
		return nil
	}
	g.reading, g.lastEnd = false, time.Time{}
	return m.railGitRead()
}

func (m *OS) applyRailGit(msg railGitMsg) tea.Cmd {
	g := &m.railGit
	if msg.seq != g.seq || msg.dir != g.dir {
		return nil
	}
	g.reading = false
	g.lastEnd = time.Now()
	g.lastTook = g.lastEnd.Sub(g.started)
	g.root = msg.root
	g.marks, g.untracked = msg.marks, msg.unt
	g.dirs = railGitDirs(msg.marks, msg.unt)
	g.watchSnap = railGitWatchSnap{}
	g.gen++
	var next tea.Cmd
	if g.again {
		g.again = false
		next = m.railGitRead()
	}
	return batchCmds(next, m.railGitWatch())
}

func railGitDirs(marks map[string]string, unt []string) map[string]bool {
	if len(marks) == 0 && len(unt) == 0 {
		return nil
	}
	dirs := map[string]bool{}
	add := func(p string) {
		for dir := path.Dir(p); dir != "." && dir != "/" && !dirs[dir]; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	for p := range marks {
		add(p)
	}
	for _, u := range unt {
		u = strings.TrimSuffix(u, "/")
		dirs[u] = true
		add(u)
	}
	return dirs
}

func readRailGit(dir string) (root string, marks map[string]string, unt []string) {
	repo := gitstate.Find(dir)
	if repo.Root == "" || repo.JJ {
		return "", nil, nil
	}
	root = filepath.Clean(repo.Root)
	prefix, ok := railGitPrefix(root, dir)
	if !ok {
		return root, nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), railGitTimeout)
	defer cancel()
	cmd := childproc.Git(ctx, dir, "status", "--porcelain", "-z",
		"--untracked-files=normal", "--ignore-submodules=dirty", "--", ".")
	cmd.Env = append(cmd.Env, "GIT_PAGER=cat", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return root, nil, nil
	}
	if err := cmd.Start(); err != nil {
		return root, nil, nil
	}
	data, _ := io.ReadAll(io.LimitReader(out, railGitMaxOut))
	if len(data) == railGitMaxOut {
		cancel()
	}
	_ = cmd.Wait()
	marks, unt = parseRailGit(data, prefix)
	return root, marks, unt
}

func railGitPrefix(root, dir string) (string, bool) {
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		dir = d
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", false
	}
	if rel == "." {
		return "", true
	}
	return filepath.ToSlash(rel) + "/", true
}

func parseRailGit(data []byte, prefix string) (map[string]string, []string) {
	var marks map[string]string
	var unt []string
	for len(data) > 0 {
		i := bytes.IndexByte(data, 0)
		if i < 0 {
			break
		}
		ent := data[:i]
		data = data[i+1:]
		if len(ent) < 4 {
			continue
		}
		x, y := ent[0], ent[1]
		if x == 'R' || x == 'C' {
			if j := bytes.IndexByte(data, 0); j >= 0 {
				data = data[j+1:]
			} else {
				data = nil
			}
		}
		p, ok := strings.CutPrefix(string(ent[3:]), prefix)
		if !ok || p == "" {
			continue
		}
		letter := railGitLetter(x, y)
		if letter == "" {
			continue
		}
		if letter == review.StatusUntracked && strings.HasSuffix(p, "/") {
			unt = append(unt, p)
			continue
		}
		if marks == nil {
			marks = map[string]string{}
		}
		marks[p] = letter
		if len(marks) >= railGitMaxMarks {
			break
		}
	}
	return marks, unt
}

const railGitConflict = "C"

const railGitFolder = "."

func railGitLetter(x, y byte) string {
	switch {
	case x == '?' && y == '?':
		return review.StatusUntracked
	case x == '!':
		return ""
	case x == 'U' || y == 'U' || x == 'A' && y == 'A' || x == 'D' && y == 'D':
		return railGitConflict
	case x == 'R':
		return review.StatusRenamed
	case x == 'A' || x == 'C':
		return review.StatusAdded
	case x == 'D' || y == 'D':
		return review.StatusDeleted
	}
	return review.StatusModified
}

func (m *OS) railGitMark(key string, dir bool) string {
	g := &m.railGit
	if g.dir == "" || g.dir != m.filesView.Dir || !m.Settings.SidebarFilesGitStatus {
		return ""
	}
	if l, ok := g.marks[key]; ok && !dir {
		return l
	}
	if dir {
		if l, ok := g.marks[key]; ok && l != review.StatusUntracked {
			return l
		}
		if g.dirs[key] {
			return railGitFolder
		}
		return ""
	}
	for _, u := range g.untracked {
		if strings.HasPrefix(key, u) {
			return review.StatusUntracked
		}
	}
	return ""
}

func railGitInk(letter string, pal chromekit.Palette) color.Color {
	if letter == railGitConflict {
		return pal.Warn
	}
	return reviewStatusColor(letter, pal)
}

func (m *OS) railGitRight(row fileRowSpec, bg color.Color, pal chromekit.Palette) (right string, w int, nameInk color.Color) {
	if row.Kind != sidebarRowFileEntry {
		return "", 0, nil
	}
	letter := m.railGitMark(row.Key, row.Dir)
	switch letter {
	case "":
		return "", 0, nil
	case railGitFolder:
		dot := "●"
		if chromekit.UseASCII() || m.Settings.UseASCIIOnly {
			dot = "*"
		}
		return sidebarStyle(bg, pal.FgDim).Render(dot), 1, nil
	}
	ink := theme.ReadableAt(railGitInk(letter, pal), m.sidebarGroundOr(bg), theme.ContrastFloor)
	return sidebarStyle(bg, ink).Bold(true).Render(letter), 1, ink
}

func (m *OS) railGitWatchTargets() (dirs []string, key string) {
	g := &m.railGit
	if g.root == "" {
		return nil, ""
	}
	seen := map[string]bool{}
	add := func(dir string) {
		if dir != "" && !seen[dir] && len(dirs) < reviewLiveMax {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	add(g.dir)
	if gd, ok := gitstate.WatchDirs(g.root); ok {
		for _, dir := range gd {
			add(dir)
		}
	}
	if m.filesTreeOn() {
		open := make([]string, 0, len(m.filesTree.dirs))
		for dir := range m.filesTree.dirs {
			open = append(open, dir)
		}
		slices.Sort(open)
		for _, dir := range open {
			add(dir)
		}
	}
	return dirs, strings.Join(dirs, "\x00")
}

func (m *OS) railGitWatch() tea.Cmd {
	g := &m.railGit
	if m.Client == ClientUnknown {
		return nil
	}
	snap := railGitWatchSnap{
		ok:      true,
		root:    g.root,
		dir:     g.dir,
		treeOn:  m.filesTreeOn(),
		treeGen: m.filesTree.gen,
		treeLen: len(m.filesTree.dirs),
	}
	if g.watchSnap == snap {
		return nil
	}
	g.watchSnap = snap
	dirs, key := m.railGitWatchTargets()
	if key == g.key {
		return nil
	}
	g.key = key
	if g.lgen == 0 {
		g.lgen = m.railGitLive.gen + 1
	}
	gen := g.lgen
	lv := &m.railGitLive
	return func() tea.Msg {
		ok := lv.retarget(gen, key, dirs, nil)
		return railGitReadyMsg{gen: gen, key: key, ok: ok}
	}
}

func (m *OS) applyRailGitReady(msg railGitReadyMsg) tea.Cmd {
	g := &m.railGit
	if msg.gen != g.lgen || msg.key != g.key {
		return nil
	}
	was := g.on
	g.on = msg.ok
	if msg.ok && !was {
		return m.railGitListen(msg.gen)
	}
	return nil
}

func (m *OS) railGitListen(gen uint64) tea.Cmd {
	lv := &m.railGitLive
	lv.mu.Lock()
	ch, stop := lv.ch, lv.stop
	lv.mu.Unlock()
	if ch == nil || stop == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case <-ch:
		case <-stop:
			return nil
		}
		if !dirwatch.AfterBurst(ch, stop) {
			return nil
		}
		return railGitChangedMsg{gen: gen}
	}
}

func (m *OS) applyRailGitChanged(msg railGitChangedMsg) tea.Cmd {
	g := &m.railGit
	if msg.gen != g.lgen || g.dir == "" {
		return nil
	}
	if g.reading {
		g.again = true
	} else {
		g.stale = true
	}
	return m.railGitListen(msg.gen)
}

func (m *OS) railGitStop() {
	lv := &m.railGitLive
	m.railGit = railGitState{gen: m.railGit.gen + 1, seq: m.railGit.seq + 1}
	go railGitEndWatch(lv)
}

func (m *OS) stopRailGitWatch() {
	m.railGit = railGitState{gen: m.railGit.gen + 1, seq: m.railGit.seq + 1}
	railGitEndWatch(&m.railGitLive)
}

func railGitEndWatch(lv *reviewLive) {
	lv.mu.Lock()
	defer lv.mu.Unlock()
	if lv.set != nil {
		lv.set.Close()
		lv.set = nil
	}
	lv.closeStop()
	lv.ch, lv.key = nil, ""
	lv.gen++
}
