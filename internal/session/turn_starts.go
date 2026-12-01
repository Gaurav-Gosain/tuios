package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

const turnStartsKept = 64

type turnStart struct {
	pane, session string
	turn          uint64
	tree          string
	at, snapped   int64
	late          []string
}

type turnMarks struct {
	mu     sync.Mutex
	stamps map[string]*worktree.Stamp
	starts map[string][]turnStart
}

func (t *turnMarks) setStamp(root string, st *worktree.Stamp) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stamps == nil {
		t.stamps = map[string]*worktree.Stamp{}
	}
	if old := t.stamps[root]; old != nil && old != st {
		old.Close()
	}
	t.stamps[root] = st
}

func (t *turnMarks) stamp(root string) *worktree.Stamp {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.stamps[root]
}

func (t *turnMarks) addStart(root string, s turnStart) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.starts == nil {
		t.starts = map[string][]turnStart{}
	}
	list := append(t.starts[root], s)
	if len(list) > turnStartsKept {
		list = list[len(list)-turnStartsKept:]
	}
	t.starts[root] = list
}

func (t *turnMarks) startsOf(root string) []turnStart {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]turnStart(nil), t.starts[root]...)
}

func (t *turnMarks) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, st := range t.stamps {
		st.Close()
	}
	t.stamps = nil
}

func turnStartWanted(ev SessionEvent) bool {
	return ev.Type == EventAgentState && AgentState(ev.State) == AgentStateWorking && ev.hookPrevState != string(AgentStateWorking)
}

func (d *Daemon) noteTurnStart(s *Session, ev SessionEvent) {
	if d.checkpoints.off.Load() || !turnStartWanted(ev) {
		return
	}
	window, turn, began := ev.Window, ev.completionSeq+1, time.Now().UnixNano()
	d.goTracked(func() { d.takeTurnStart(s, window, turn, began) })
}

func (d *Daemon) takeTurnStart(s *Session, window string, turn uint64, began int64) {
	if d.ctx.Err() != nil {
		return
	}
	var target WindowState
	found := false
	d.forWindowState(s, window, func(w WindowState) { target, found = w, true })
	if !found {
		return
	}
	repo, verr := d.paneRepo(s, target)
	if verr != nil {
		return
	}
	ctx, cancel := context.WithTimeout(d.ctx, checkpointTimeout)
	defer cancel()
	d.checkpoints.gitMu.Lock()
	defer d.checkpoints.gitMu.Unlock()
	start := time.Now()
	last := d.turnMarks.stamp(repo.root)
	changed := true
	if last != nil {
		c, err := last.Changed(ctx, repo.root)
		if err != nil {
			LogBasic("Turn start of window %s in %s: the check failed: %v", shortWindowID(window), repo.root, err)
			return
		}
		changed = c
	}
	checked := time.Since(start)
	if !changed {
		LogBasic("Turn start of window %s in %s: no change since the last snapshot, checked in %s", shortWindowID(window), repo.root, checked.Round(time.Microsecond))
		return
	}
	st, _, err := worktree.SnapshotStamp(ctx, repo.root, d.checkpoints.maxUntracked.Load())
	if err != nil {
		if !errors.Is(err, worktree.ErrNoStamp) {
			LogBasic("Turn start of window %s in %s: the snapshot failed: %v", shortWindowID(window), repo.root, err)
		}
		return
	}
	if last == nil || st.Tree != last.Tree {
		from := "HEAD"
		if last != nil {
			from = last.Tree
		}
		late := writtenSince(ctx, repo.root, from, st.Tree, began)
		d.turnMarks.addStart(repo.root, turnStart{pane: window, session: s.Name(), turn: turn, tree: st.Tree, at: start.UnixNano(), snapped: time.Now().UnixNano(), late: late})
	}
	d.turnMarks.setStamp(repo.root, st)
	LogBasic("Turn start of window %s in %s: changed, checked in %s, snapshot in %s", shortWindowID(window), repo.root, checked.Round(time.Microsecond), (time.Since(start) - checked).Round(time.Millisecond))
}

func writtenSince(ctx context.Context, root, from, tree string, began int64) []string {
	paths, err := worktree.ChangedPaths(ctx, root, from, tree)
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range paths {
		fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(p)))
		if err == nil && fi.ModTime().UnixNano() >= began {
			out = append(out, p)
		}
	}
	return out
}
