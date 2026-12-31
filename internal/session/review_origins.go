package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

const (
	reviewOriginSteps = 64
	reviewOriginsSoon = time.Second
)

type reviewOrigin = review.Author

type reviewOriginCache struct {
	mu   sync.Mutex
	diff map[string]string
}

const reviewOriginCacheMax = 512

type reviewEngines struct {
	mu      sync.Mutex
	m       map[string]*reviewEngine
	timer   *time.Timer
	origins reviewOriginCache
	unfreed int
}

type reviewEngine struct {
	eng  *review.Engine
	used time.Time
}

const (
	reviewEnginesMax = 16
	reviewEngineIdle = 2 * time.Minute
	reviewEngineFree = 4 << 20
)

func reviewEngineIdleFor() time.Duration {
	if d := testknob.Millis("review_cache_idle_ms"); d > 0 {
		return d
	}
	return reviewEngineIdle
}

func (r *reviewEngines) get(root, kind string) *review.Engine {
	key := root + "\x00" + kind
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if e := r.m[key]; e != nil {
		e.used = now
		return e.eng
	}
	if r.m == nil || len(r.m) >= reviewEnginesMax {
		r.m = map[string]*reviewEngine{}
	}
	e := &reviewEngine{eng: review.NewEngine(), used: now}
	r.m[key] = e
	if r.timer == nil {
		idle := reviewEngineIdleFor()
		r.timer = time.AfterFunc(idle, func() { r.expire(idle) })
	}
	return e.eng
}

func (r *reviewEngines) expire(idle time.Duration) {
	r.mu.Lock()
	freed, next := 0, time.Duration(0)
	now := time.Now()
	for key, e := range r.m {
		if left := idle - now.Sub(e.used); left > 0 {
			if next == 0 || left < next {
				next = left
			}
			continue
		}
		freed += e.eng.Bytes()
		delete(r.m, key)
	}
	if next > 0 {
		r.timer.Reset(next)
	} else {
		r.timer = nil
		freed += r.origins.drop()
	}
	r.unfreed += freed
	trim := r.unfreed >= reviewEngineFree || (next == 0 && r.unfreed > 0)
	if trim {
		r.unfreed = 0
	}
	r.mu.Unlock()
	if trim {
		debug.FreeOSMemory()
	}
}

func (c *reviewOriginCache) drop() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for key, out := range c.diff {
		n += len(key) + len(out)
	}
	c.diff = nil
	return n
}

func (c *reviewOriginCache) read(dir string, eng *review.Engine) review.OriginDiffs {
	return func(ctx context.Context, from, to string, paths []string) (string, error) {
		if to == "" {
			return review.WorkStepDiff(ctx, dir, from, paths, eng)
		}
		key := from + " " + to + " " + strings.Join(paths, "\x00")
		c.mu.Lock()
		out, ok := c.diff[key]
		c.mu.Unlock()
		if ok {
			return out, nil
		}
		out, err := review.StepDiff(ctx, dir, from, to, paths)
		if err != nil {
			return "", err
		}
		c.mu.Lock()
		if c.diff == nil || len(c.diff) >= reviewOriginCacheMax {
			c.diff = map[string]string{}
		}
		c.diff[key] = out
		c.mu.Unlock()
		return out, nil
	}
}

func sameRoot(path, root string) bool {
	if clean := filepath.Clean(path); filepath.Base(clean) != filepath.Base(root) {
		if st, err := os.Lstat(clean); err != nil || st.Mode()&os.ModeSymlink == 0 {
			return false
		}
	}
	return canonRoot(path) == root
}

var errAuthorsPending = errors.New("the checkpoints are still being read")

func (d *Daemon) reviewTurns(ctx context.Context, root string, soon bool) ([]worktree.Checkpoint, error) {
	read, cancel := ctx, context.CancelFunc(func() {})
	if soon {
		read, cancel = context.WithTimeout(ctx, reviewOriginsSoon)
	}
	defer cancel()
	turns, err := d.checkpoints.index.Turns(read, root, func(path string) bool { return sameRoot(path, root) }, reviewOriginSteps)
	if err != nil && read.Err() != nil {
		d.warmCheckpoints(root)
		return nil, errAuthorsPending
	}
	return turns, err
}

func (d *Daemon) reviewOrigins(ctx context.Context, repo reviewRepo, diff *review.Diff, soon bool) ([]reviewOrigin, error) {
	authors := []reviewOrigin{{Kind: "person"}}
	panes := d.reviewPanes(repo.root)
	d.awaitCheckpoints(ctx, panes)
	turns, err := d.reviewTurns(ctx, repo.root, soon)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(turns, func(i, j int) bool { return turns[i].At < turns[j].At })
	type mark struct {
		tree  string
		at    int64
		cp    *worktree.Checkpoint
		start *turnStart
	}
	var marks []mark
	for i := range turns {
		marks = append(marks, mark{tree: turns[i].Tree, at: turns[i].At, cp: &turns[i]})
	}
	for _, s := range d.turnMarks.startsOf(repo.root) {
		marks = append(marks, mark{tree: s.tree, at: s.at, start: &s})
	}
	sort.SliceStable(marks, func(i, j int) bool { return marks[i].at < marks[j].at })

	type turnKey struct {
		pane string
		turn uint64
	}
	type turnEnd struct {
		author int
		at     int64
	}
	ends := map[turnKey]turnEnd{}
	cpAuthor := map[*worktree.Checkpoint]int{}
	for _, mk := range marks {
		cp := mk.cp
		if cp == nil {
			continue
		}
		a := reviewOrigin{Kind: "agent", Pane: cp.Pane, Session: cp.Session, Turn: cp.Turn, At: cp.At, Agent: "agent"}
		if p, ok := panes[cp.Pane]; ok {
			a.Agent = reviewAgentName(p.WindowState)
		}
		authors = append(authors, a)
		cpAuthor[cp] = len(authors) - 1
		ends[turnKey{cp.Pane, cp.Turn}] = turnEnd{len(authors) - 1, cp.At}
	}
	last := 0
	var working []agentPane
	for _, p := range panes {
		if p.AgentState == AgentStateWorking {
			working = append(working, p)
		}
	}
	now := time.Now().UnixNano()
	if len(working) == 1 {
		w := working[0]
		authors = append(authors, reviewOrigin{Kind: "agent", Agent: reviewAgentName(w.WindowState), Pane: w.ID, Turn: w.CompletionSeq + 1, Working: true})
		last = len(authors) - 1
		ends[turnKey{w.ID, w.CompletionSeq + 1}] = turnEnd{last, now}
	}

	var steps []review.OriginStep
	from := diff.BaseSHA
	var prevAt int64
	for _, mk := range marks {
		step := review.OriginStep{From: from, To: mk.tree}
		switch {
		case mk.cp != nil:
			cp := mk.cp
			step.Author = cpAuthor[cp]
			if p, ok := panes[cp.Pane]; ok {
				step.Judge = d.reviewJudge(p.sess, cp.Pane, repo.root, prevAt, cp.At)
			}
			if step.Judge != nil {
				authors = append(authors, reviewOrigin{Kind: "person", Pane: cp.Pane, Session: cp.Session, Turn: cp.Turn})
				step.Person = len(authors) - 1
			}
		case mk.start != nil:
			s := mk.start
			end, ok := ends[turnKey{s.pane, s.turn}]
			if p, live := panes[s.pane]; ok && live {
				if step.Judge = d.reviewClaim(p.sess, s.pane, repo.root, prevAt, end.at, s.snapped); step.Judge != nil {
					step.Author = end.author
				}
			}
			if step.Judge == nil && ok && len(s.late) > 0 {
				step.Author, step.Judge = end.author, writtenDuring(s.late)
			}
		}
		steps = append(steps, step)
		from, prevAt = mk.tree, mk.at
	}
	final := review.OriginStep{From: from, To: diff.TreeSHA, Author: last}
	if len(working) == 1 {
		w := working[0]
		final.Judge = d.reviewJudge(w.sess, w.ID, repo.root, prevAt, now)
		if final.Judge != nil {
			authors = append(authors, reviewOrigin{Kind: "person", Pane: w.ID, Session: w.sess.Name(), Turn: w.CompletionSeq + 1})
			final.Person = len(authors) - 1
		}
	}
	steps = append(steps, final)
	if err := review.Origins(ctx, diff.Files, steps, d.reviewEngines.origins.read(repo.root, d.reviewEngines.get(repo.root, "origins")), last); err != nil {
		return nil, err
	}
	review.NameHunks(diff.Files, authors)
	return authors, nil
}

type agentPane struct {
	*WindowState
	sess *Session
}

func (d *Daemon) reviewPanes(root string) map[string]agentPane {
	out := map[string]agentPane{}
	for _, sess := range d.manager.AllSessions() {
		st := sess.GetState()
		for i := range st.Windows {
			w := &st.Windows[i]
			if w.AgentHarness == "" && w.AgentKind == "" {
				continue
			}
			if r, verr := d.paneRepo(sess, w); verr == nil && r.root == root {
				out[w.ID] = agentPane{WindowState: w, sess: sess}
			}
		}
	}
	return out
}

func reviewAgentName(w *WindowState) string {
	for _, s := range []string{w.AgentHarness, w.AgentKind, w.CustomName, w.Title} {
		if s = AgentName(s, 40); s != "" {
			return s
		}
	}
	return "agent"
}

func writtenDuring(late []string) func(path, text string) review.Verdict {
	return func(path, _ string) review.Verdict {
		if slices.Contains(late, path) {
			return review.Unsure
		}
		return review.NotMade
	}
}
