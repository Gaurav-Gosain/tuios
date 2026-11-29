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
	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// # Git marks in the rail's files section
//
// A file the listing shows that git sees as changed carries a letter at the
// right edge of its row, and its name takes the letter's ink: M modified, A
// added, U untracked, D deleted, R renamed, C in conflict. The letters are the
// ones VS Code uses, and the letters and inks are the Files view's
// (files_view_git.go). A folder that holds a change carries the Files view's
// quiet dot.
// appearance.sidebar.files_git_status turns the marks off.
//
// The marks come from one git status of the listed folder, -z and limited to
// the folder by its pathspec, so a large repository is walked only under the
// folder on screen. Only a listing of this machine has marks: a folder of
// another machine is on a disk git here cannot read.
//
// What it costs:
//
//   - A folder in no repository costs a few file name reads (gitstate.Find),
//     off the update goroutine, and no git runs.
//   - git runs when the section comes to a folder, and again when something
//     the marks show can have moved: a file in the listed folder or in an open
//     tree folder is written, made or removed, the repository's git folders
//     change (a stage, a commit, a checkout), or the command in the listing's
//     pane ends. One dirwatch content set watches those folders.
//   - The reads are paced by their own cost, as the Files view's are: the next
//     starts no sooner than railGitGap after the last ended, or four times as
//     long as the last took.
//   - Each read has railGitTimeout and reads at most railGitMaxOut of output.
//     A read that hits either shows what it parsed.
//   - Nothing runs while nothing changes, and nothing runs while the section
//     is off the screen. The watch ends with the section.

// railGitGap is the least time between the end of one read and the start of
// the next.
const railGitGap = 250 * time.Millisecond

// railGitTimeout bounds one git status.
const railGitTimeout = 3 * time.Second

// railGitMaxOut bounds the output one git status may give, in bytes.
const railGitMaxOut = 4 << 20

// railGitMaxMarks bounds the marks one read keeps.
const railGitMaxMarks = 20000

// railGitState is the files section's git marks and the state of their reads.
type railGitState struct {
	// dir is the listed folder the marks are for, and root its repository's
	// work tree, "" outside one.
	dir, root string
	// marks is each changed path's letter, by its path from dir, slash
	// separated. dirs is each folder from dir that holds a mark, and
	// untracked each untracked folder git did not walk into, with a trailing
	// slash.
	marks     map[string]string
	dirs      map[string]bool
	untracked []string
	// gen moves when the marks change, for the rail's frame cache. seq stamps
	// the reads, so an answer for a folder since left is dropped.
	gen, seq uint64
	// reading is set while a read runs, again when a change came in during
	// it, and stale when a change came in with no read running.
	reading, again, stale bool
	started, lastEnd      time.Time
	lastTook              time.Duration
	// key is the watch's targets, and on says the watch is up. lgen tells
	// this section's watch from one since ended.
	key  string
	on   bool
	lgen uint64
	// fg is the command the listing's pane ran when the sync last looked.
	fg string
}

// railGitMsg is one read of the listed folder.
type railGitMsg struct {
	seq   uint64
	dir   string
	root  string
	marks map[string]string
	unt   []string
}

// railGitGoMsg starts the read the pace held back.
type railGitGoMsg struct{ seq uint64 }

// railGitReadyMsg says whether the watch is up.
type railGitReadyMsg struct {
	gen uint64
	key string
	ok  bool
}

// railGitChangedMsg says something the marks show changed on disk.
type railGitChangedMsg struct{ gen uint64 }

// railGitWanted reports whether the marks are on and the section shows a
// readable listing of this machine. shown is whether either rail draws the
// files section.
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
		// The marks are by path from the folder, so the old ones say nothing
		// about the new folder. They go at once.
		g.dir, g.root = dir, ""
		g.marks, g.dirs, g.untracked = nil, nil, nil
		g.reading, g.again, g.stale = false, false, false
		g.lastEnd, g.lastTook = time.Time{}, 0
		g.seq++
		g.gen++
		return tea.Batch(m.railGitRead(), m.railGitWatch())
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
	return tea.Batch(cmds...)
}

// railGitCommandEnded reports whether the command in the listing's pane has
// ended since the last look: a git add or a git commit typed there changes
// the marks.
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

// railGitRead reads the listed folder now, or holds the read: until the read
// out ends, or until the pace allows.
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

// applyRailGitGo starts the read the pace held back.
func (m *OS) applyRailGitGo(msg railGitGoMsg) tea.Cmd {
	g := &m.railGit
	if msg.seq != g.seq || !g.reading {
		return nil
	}
	g.reading, g.lastEnd = false, time.Time{}
	return m.railGitRead()
}

// applyRailGit takes a read in.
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
	g.gen++
	var next tea.Cmd
	if g.again {
		g.again = false
		next = m.railGitRead()
	}
	return tea.Batch(next, m.railGitWatch())
}

// railGitDirs is each folder that holds a mark.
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

// readRailGit runs git status in dir and answers its repository's work tree
// and the marks by path from dir. It answers no root outside a repository,
// and no marks in a jj workspace, where git's index is jj's export and not a
// record of what was staged.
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
	// Porcelain v1 with -z: its paths are from the work tree's root, and its
	// format is fixed by git's compatibility promise. The pathspec keeps the
	// walk under the listed folder. Untracked folders are one entry, not a
	// walk of every file in them.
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
		// Past the bound: what was read is kept, and git is ended.
		cancel()
	}
	_ = cmd.Wait()
	marks, unt = parseRailGit(data, prefix)
	return root, marks, unt
}

// railGitPrefix is dir's path from root, slash separated with a trailing
// slash, "" for root itself. Both are taken with their links resolved, as
// git takes them.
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

// parseRailGit reads git status --porcelain -z output into marks by path
// from the folder whose path from the root is prefix. A rename's entry is
// followed by the path it came from, which is skipped.
func parseRailGit(data []byte, prefix string) (map[string]string, []string) {
	var marks map[string]string
	var unt []string
	for len(data) > 0 {
		i := bytes.IndexByte(data, 0)
		if i < 0 {
			// The output was cut inside an entry.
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

// railGitConflict is the letter of a path in conflict. The review has no
// such status: a conflict stops a review before it is drawn.
const railGitConflict = "C"

// railGitFolder is the mark of a folder that holds a change.
const railGitFolder = "."

// railGitLetter is the letter of one status entry's two columns, "" for an
// entry the rail does not mark. The letters are the Files view's.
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

// railGitMark is the mark of the entry at key, its path from the listed
// folder: a changed file's letter, or railGitFolder for a folder that holds
// a change.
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
			// A submodule is a folder git marks as one path.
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

// railGitInk is the ink of a letter, the Files view's: the name and the
// letter take it.
func railGitInk(letter string, pal overlay.Palette) color.Color {
	if letter == railGitConflict {
		return pal.Warn
	}
	return reviewStatusColor(letter, pal)
}

// railGitRight is the styled mark at the right of a row and its width, and
// the ink the name takes, nil to keep the row's own.
func (m *OS) railGitRight(row fileRowSpec, bg color.Color, pal overlay.Palette) (right string, w int, nameInk color.Color) {
	if row.Kind != sidebarRowFileEntry {
		return "", 0, nil
	}
	letter := m.railGitMark(row.Key, row.Dir)
	switch letter {
	case "":
		return "", 0, nil
	case railGitFolder:
		dot := "●"
		if overlay.UseASCII() || m.Settings.UseASCIIOnly {
			dot = "*"
		}
		return sidebarStyle(bg, pal.FgDim).Render(dot), 1, nil
	}
	ink := theme.ReadableAt(railGitInk(letter, pal), m.sidebarGroundOr(bg), theme.ContrastFloor)
	return sidebarStyle(bg, ink).Bold(true).Render(letter), 1, ink
}

// railGitWatchTargets is what the watch looks at: the listed folder, each
// open tree folder under it, and the repository's git folders.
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

// railGitWatch points the watch at what the marks show, off the update
// goroutine. It returns nil when the watch is up on the same targets. A model
// nobody named watches nothing, for the reason fileWatchTarget gives.
func (m *OS) railGitWatch() tea.Cmd {
	g := &m.railGit
	if m.Client == ClientUnknown {
		return nil
	}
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

// applyRailGitReady starts the listener the first time the watch is up.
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

// railGitListen waits for a change, lets the burst settle, and reports it.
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

// applyRailGitChanged marks the marks stale, for the next sync to read, and
// listens for the next change.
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

// railGitStop drops the marks and ends their watch, off the update goroutine.
func (m *OS) railGitStop() {
	lv := &m.railGitLive
	m.railGit = railGitState{gen: m.railGit.gen + 1, seq: m.railGit.seq + 1}
	go railGitEndWatch(lv)
}

// stopRailGitWatch ends the marks' watch for good, when the client exits. An
// SSH or web client is a goroutine in a long-lived server, so a watch left up
// would keep its listener and the model alive after the session ended.
func (m *OS) stopRailGitWatch() {
	m.railGit = railGitState{gen: m.railGit.gen + 1, seq: m.railGit.seq + 1}
	railGitEndWatch(&m.railGitLive)
}

// railGitEndWatch closes the watch's set and its stop channel.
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
