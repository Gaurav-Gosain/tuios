package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const reviewLiveGap = 150 * time.Millisecond

const reviewLiveCostShare = 4

const reviewLiveHold = 300 * time.Millisecond

const reviewAuthorsAgain = 2 * time.Second

const (
	reviewLiveMax  = 256
	reviewLiveDirs = 2048
)

type reviewLive struct {
	mu   sync.Mutex
	set  *dirwatch.Set
	gen  uint64
	key  string
	ch   chan struct{}
	stop chan struct{}
}

type reviewLiveState struct {
	on, off              bool
	key                  string
	reading, again, held bool
	asking               bool
	started, lastEnd     time.Time
	lastTook             time.Duration
}

// ReviewLiveReadyMsg says whether a review's watch is up.
type ReviewLiveReadyMsg struct {
	Gen uint64
	Key string
	OK  bool
}

// ReviewLiveChangedMsg says something the review shows changed on disk, or,
// with Held, that a change held for the note editor should look again.
type ReviewLiveChangedMsg struct {
	Gen  uint64
	Held bool
}

func (m *OS) reviewLiveTargets() (dirs, files []string, key string) {
	r := &m.review
	d := r.diff
	if d == nil || d.Worktree == "" || d.Against != "" || r.host != "" || m.AttachedHost != "" {
		return nil, nil, ""
	}
	root := d.Worktree
	seen := map[string]bool{}
	add := func(dir string) {
		if dir != "" && !seen[dir] && len(dirs) < reviewLiveMax {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	add(root)
	if gd, ok := gitstate.WatchDirs(root); ok {
		for _, dir := range gd {
			add(dir)
		}
	}
	for _, f := range d.Files {
		p := filepath.Join(root, filepath.FromSlash(f.Path))
		add(filepath.Dir(p))
		if len(files) < reviewLiveMax {
			files = append(files, p)
		}
	}
	slices.Sort(files)
	return dirs, files, strings.Join(dirs, "\x00") + "\x01" + strings.Join(files, "\x00")
}

func (m *OS) reviewLiveSync() tea.Cmd {
	r := &m.review
	if !r.open || m.Client == ClientUnknown {
		return nil
	}
	dirs, files, key := m.reviewLiveTargets()
	if key == r.live.key && (r.live.on || r.live.off) {
		return nil
	}
	r.live.key = key
	gen := r.gen
	lv := &m.reviewLive
	root := ""
	if r.diff != nil {
		root = r.diff.Worktree
	}
	return func() tea.Msg {
		ok := lv.retarget(gen, key, dirs, files)
		if ok {
			lv.widen(gen, key, reviewTrackedDirs(root, dirs))
		}
		return ReviewLiveReadyMsg{Gen: gen, Key: key, OK: ok}
	}
}

func (lv *reviewLive) widen(gen uint64, key string, dirs []string) {
	lv.mu.Lock()
	defer lv.mu.Unlock()
	if lv.set == nil || lv.gen != gen || lv.key != key {
		return
	}
	for _, dir := range dirs {
		_ = lv.set.Add(dir)
	}
}

func (lv *reviewLive) retarget(gen uint64, key string, dirs, files []string) bool {
	lv.mu.Lock()
	defer lv.mu.Unlock()
	if lv.set != nil {
		lv.set.Close()
		lv.set = nil
	}
	if lv.gen != gen || lv.ch == nil {
		lv.closeStop()
		lv.gen, lv.ch, lv.stop = gen, make(chan struct{}, 1), make(chan struct{})
	}
	lv.key = key
	if len(dirs) == 0 {
		return false
	}
	ch := lv.ch
	set, err := dirwatch.NewContentSet(func(string) { dirwatch.Nudge(ch) })
	if err != nil {
		return false
	}
	if set.Add(dirs[0]) != nil {
		set.Close()
		return false
	}
	for _, dir := range dirs[1:] {
		_ = set.Add(dir)
	}
	for _, f := range files {
		_ = set.AddFile(f)
	}
	lv.set = set
	return true
}

func (lv *reviewLive) closeStop() {
	if lv.stop != nil {
		close(lv.stop)
		lv.stop = nil
	}
}

func (m *OS) reviewLiveStop() {
	lv := &m.reviewLive
	go func() {
		lv.mu.Lock()
		defer lv.mu.Unlock()
		if lv.set != nil {
			lv.set.Close()
			lv.set = nil
		}
		lv.closeStop()
		lv.ch, lv.key = nil, ""
	}()
}

func (m *OS) reviewLiveListen(gen uint64) tea.Cmd {
	lv := &m.reviewLive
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
		return ReviewLiveChangedMsg{Gen: gen}
	}
}

func (m *OS) applyReviewLiveReady(msg ReviewLiveReadyMsg) tea.Cmd {
	r := &m.review
	if msg.Gen != r.gen || !r.open || msg.Key != r.live.key {
		return nil
	}
	was := r.live.on
	r.live.on, r.live.off = msg.OK, !msg.OK
	if !msg.OK {
		return nil
	}
	var listen tea.Cmd
	if !was {
		listen = m.reviewLiveListen(msg.Gen)
	}
	return batchCmds(listen, m.reviewLiveRead())
}

func (m *OS) applyReviewLiveChanged(msg ReviewLiveChangedMsg) tea.Cmd {
	r := &m.review
	if msg.Gen != r.gen || !r.open {
		return nil
	}
	if msg.Held {
		r.live.asking = false
	}
	var listen tea.Cmd
	if !msg.Held {
		listen = m.reviewLiveListen(msg.Gen)
	}
	return batchCmds(listen, m.reviewLiveRead())
}

func (m *OS) reviewAuthorsLater() tea.Cmd {
	if d := m.review.diff; d == nil || !d.AuthorsPending || m.review.live.asking {
		return nil
	}
	m.review.live.asking = true
	gen := m.review.gen
	return tea.Tick(reviewAuthorsAgain, func(time.Time) tea.Msg { return ReviewLiveChangedMsg{Gen: gen, Held: true} })
}

func (m *OS) reviewLiveRead() tea.Cmd {
	r := &m.review
	gen := r.gen
	switch {
	case r.editor != nil:
		r.live.held = true
		return tea.Tick(reviewLiveHold, func(time.Time) tea.Msg { return ReviewLiveChangedMsg{Gen: gen, Held: true} })
	case r.live.reading:
		r.live.again = true
		return nil
	}
	r.live.held = false
	wait := max(reviewLiveGap, reviewLiveCostShare*r.live.lastTook)
	if until := time.Until(r.live.lastEnd.Add(wait)); until > 0 {
		r.live.reading = true
		return tea.Tick(until, func(time.Time) tea.Msg { return reviewLiveGoMsg{gen: gen} })
	}
	return m.reviewLiveStart()
}

type reviewLiveGoMsg struct{ gen uint64 }

func (m *OS) reviewLiveStart() tea.Cmd {
	r := &m.review
	r.live.reading, r.live.again = true, false
	r.live.started = time.Now()
	cmd := m.reviewLoadCmd(r.query, false)
	return func() tea.Msg {
		msg := cmd()
		if d, ok := msg.(ReviewDiffMsg); ok {
			d.Live = true
			return d
		}
		return msg
	}
}

func (m *OS) applyReviewLiveGo(msg reviewLiveGoMsg) tea.Cmd {
	r := &m.review
	if msg.gen != r.gen || !r.open {
		return nil
	}
	r.live.reading = false
	return m.reviewLiveRead()
}

func (m *OS) reviewLiveDone() tea.Cmd {
	r := &m.review
	r.live.reading = false
	r.live.lastEnd = time.Now()
	r.live.lastTook = r.live.lastEnd.Sub(r.live.started)
	if r.live.again {
		r.live.again = false
		return m.reviewLiveRead()
	}
	return nil
}

type reviewLiveAnchor struct {
	path   string
	kind   reviewRowKind
	op     string
	text   string
	note   string
	at     int
	screen int
	ok     bool
}

func (m *OS) reviewLiveMark() reviewLiveAnchor {
	r := &m.review
	e := r.currentFile()
	rows := m.reviewRows(m.reviewRowsWidth())
	if e == nil || r.cursor < 0 || r.cursor >= len(rows) {
		return reviewLiveAnchor{}
	}
	row := rows[r.cursor]
	a := reviewLiveAnchor{path: e.path, kind: row.kind, at: r.cursor, screen: r.cursor - r.scroll, ok: true}
	switch {
	case row.kind == reviewRowNote && row.note >= 0 && row.note < len(r.notes):
		a.note = r.notes[row.note].ID
	case e.file != nil && row.hunk >= 0 && row.hunk < len(e.file.Hunks):
		h := e.file.Hunks[row.hunk]
		l := row.line
		if row.kind == reviewRowHunk && len(h.Lines) > 0 {
			l = 0
		}
		if l >= 0 && l < len(h.Lines) {
			a.op, a.text = h.Lines[l].Op, h.Lines[l].Text
		}
	}
	return a
}

func (m *OS) reviewLiveKeep(a reviewLiveAnchor) {
	r := &m.review
	if !a.ok {
		return
	}
	e := r.currentFile()
	rows := m.reviewRows(m.reviewRowsWidth())
	if e == nil || e.path != a.path || len(rows) == 0 {
		return
	}
	best := -1
	for i, row := range rows {
		match := false
		switch {
		case a.note != "":
			match = row.kind == reviewRowNote && row.first && row.note >= 0 && row.note < len(r.notes) && r.notes[row.note].ID == a.note
		case a.text != "" || a.op != "":
			if row.kind != a.kind || e.file == nil || row.hunk < 0 || row.hunk >= len(e.file.Hunks) {
				break
			}
			h := e.file.Hunks[row.hunk]
			l := row.line
			if row.kind == reviewRowHunk && len(h.Lines) > 0 {
				l = 0
			}
			match = l >= 0 && l < len(h.Lines) && h.Lines[l].Op == a.op && h.Lines[l].Text == a.text
		}
		if match && (best < 0 || absInt(i-a.at) < absInt(best-a.at)) {
			best = i
		}
	}
	if best < 0 {
		best = min(a.at, len(rows)-1)
	}
	r.cursor = best
	r.scroll = max(best-a.screen, 0)
}

func reviewLiveDot(on bool) string {
	switch {
	case chromekit.UseASCII() && on:
		return "*"
	case chromekit.UseASCII():
		return "o"
	case on:
		return "●"
	}
	return "○"
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func reviewTrackedDirs(root string, have []string) []string {
	if root == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := review.Git(ctx, root, nil, "ls-tree", "-r", "-d", "-z", "--name-only", "HEAD")
	if err != nil {
		return nil
	}
	seen := make(map[string]bool, len(have))
	for _, d := range have {
		seen[d] = true
	}
	var rel []string
	for p := range strings.SplitSeq(out, "\x00") {
		if p != "" {
			rel = append(rel, p)
		}
	}
	sortx.SortStableFunc(rel, func(a, b string) int { return strings.Count(a, "/") - strings.Count(b, "/") })
	var dirs []string
	for _, p := range rel {
		if len(have)+len(dirs) >= reviewLiveDirs {
			break
		}
		d := filepath.Join(root, filepath.FromSlash(p))
		if !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	return dirs
}
