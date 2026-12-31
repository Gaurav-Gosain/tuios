package session

import (
	"context"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

const checkpointTimeout = 30 * time.Second

const checkpointWarmTimeout = 5 * time.Minute

const tempRemoveWait = time.Second

// RemoveTempFolders ends the git work in the temporary folders of this
// process and removes the folders. The daemon's process calls it after the
// daemon has stopped: a call that outlived the shutdown's wait would
// otherwise leave its folder in the temp dir.
func RemoveTempFolders() { worktree.RemoveTemp(tempRemoveWait) }

type checkpointer struct {
	off          atomic.Bool
	keep         atomic.Int64
	maxUntracked atomic.Int64

	gitMu     sync.Mutex
	archiveMu sync.Mutex
	config    atomic.Pointer[config.CheckpointsConfig]
	roots     map[string]map[string]bool

	mu      sync.Mutex
	due     map[string]*checkpointDue
	warming map[string]bool

	index worktree.CheckpointIndex
}

type checkpointDue struct {
	done  chan struct{}
	again bool
	turn  uint64
	state string
	text  string
}

// SetCheckpoints applies [agents.checkpoints].
func (d *Daemon) SetCheckpoints(c config.CheckpointsConfig) {
	d.checkpoints.config.Store(&c)
	d.checkpoints.off.Store(!c.On())
	d.checkpoints.keep.Store(int64(c.KeepCount()))
	d.checkpoints.maxUntracked.Store(c.MaxUntrackedBytes())
}

func (d *Daemon) checkpointKeep() int {
	if n := d.checkpoints.keep.Load(); n > 0 {
		return int(n)
	}
	return config.DefaultCheckpointKeep
}

func checkpointWanted(ev SessionEvent) bool {
	if ev.Type != EventAgentState || ev.hookPrevState != string(AgentStateWorking) {
		return false
	}
	switch AgentState(ev.State) {
	case AgentStateDone, AgentStateIdle, AgentStateNeedsInput:
		return true
	case AgentStateUnknown:
		return ev.completionSeq > ev.prevCompletionSeq
	}
	return false
}

func (d *Daemon) noteCheckpointEvent(s *Session, ev SessionEvent) {
	if d.checkpoints.off.Load() || !checkpointWanted(ev) {
		return
	}
	c := &d.checkpoints
	c.mu.Lock()
	if job, ok := c.due[ev.Window]; ok {
		job.again, job.turn, job.state, job.text = true, ev.completionSeq, ev.State, ev.hookMessage
		c.mu.Unlock()
		return
	}
	if c.due == nil {
		c.due = make(map[string]*checkpointDue)
	}
	c.due[ev.Window] = &checkpointDue{done: make(chan struct{}), turn: ev.completionSeq, state: ev.State, text: ev.hookMessage}
	c.mu.Unlock()
	window := ev.Window
	if !d.goTracked(func() { d.runCheckpoints(s, window) }) {
		c.mu.Lock()
		c.finish(window)
		c.mu.Unlock()
	}
}

func (c *checkpointer) finish(window string) {
	if job, ok := c.due[window]; ok {
		close(job.done)
		delete(c.due, window)
	}
}

func (d *Daemon) awaitCheckpoints(ctx context.Context, windows map[string]agentPane) {
	c := &d.checkpoints
	for id := range windows {
		c.mu.Lock()
		job := c.due[id]
		c.mu.Unlock()
		if job == nil {
			continue
		}
		select {
		case <-job.done:
		case <-ctx.Done():
			return
		}
	}
}

func (d *Daemon) runCheckpoints(s *Session, window string) {
	c := &d.checkpoints
	for {
		c.mu.Lock()
		job := c.due[window]
		if job == nil {
			c.mu.Unlock()
			return
		}
		meta := *job
		job.again = false
		c.mu.Unlock()

		d.takeTurnCheckpoint(s, window, meta)

		c.mu.Lock()
		if !job.again || d.ctx.Err() != nil {
			c.finish(window)
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
	}
}

func (d *Daemon) takeTurnCheckpoint(s *Session, window string, job checkpointDue) {
	if d.ctx.Err() != nil || d.checkpoints.off.Load() {
		return
	}
	target, ok := findWindowStatePtr(s.GetState(), window)
	if !ok {
		return
	}
	repo, verr := d.paneRepo(s, target)
	if verr != nil {
		return
	}
	d.rememberCheckpointRoot(window, repo.root)
	label := d.checkpointLabel(s, window, job.text)
	ctx, cancel := context.WithTimeout(d.ctx, checkpointTimeout)
	defer cancel()
	d.checkpoints.gitMu.Lock()
	defer d.checkpoints.gitMu.Unlock()
	start := time.Now()
	cp, saved, err := worktree.SaveCheckpoint(ctx, repo.root, worktree.CheckpointMeta{
		Kind:         worktree.CheckpointTurn,
		Pane:         window,
		Session:      s.Name(),
		Turn:         job.turn,
		State:        job.state,
		Label:        label,
		MaxUntracked: d.checkpoints.maxUntracked.Load(),
		KeepStamp:    func(st *worktree.Stamp) { d.turnMarks.setStamp(repo.root, st) },
	}, d.checkpointKeep())
	if err != nil {
		LogBasic("Checkpoint of window %s in %s failed: %v", shortWindowID(window), repo.root, err)
		return
	}
	if saved {
		d.goTracked(func() { d.maintainCheckpoints(repo.root, "") })
		LogBasic("Checkpoint %d of window %s in %s took %s", cp.N, shortWindowID(window), repo.root, time.Since(start).Round(time.Millisecond))
	}
}

func (d *Daemon) checkpointLabel(s *Session, window, fallback string) string {
	entries, _, _ := d.activity.read(s.ID, window)
	var ended string
	for _i := len(entries) - 1; _i >= 0; _i-- {
		e := entries[_i]
		switch e.Kind {
		case ActivityPrompt:
			if e.Text != "" {
				return e.Text
			}
		case ActivityTurnEnd:
			if ended == "" {
				ended = e.Text
			}
		}
	}
	if ended != "" {
		return ended
	}
	return fallback
}

func (d *Daemon) dropCheckpointsOf(repoRoot, root string) {
	ctx, cancel := context.WithTimeout(d.ctx, checkpointTimeout)
	defer cancel()
	d.checkpoints.gitMu.Lock()
	defer d.checkpoints.gitMu.Unlock()
	n, err := d.checkpoints.index.DeleteOf(ctx, repoRoot, root)
	switch {
	case err != nil:
		LogBasic("The checkpoints of %s were not removed: %v", root, err)
	case n > 0:
		LogBasic("Removed %d checkpoints of %s", n, root)
	}
}

func (d *Daemon) warmCheckpoints(root string) {
	c := &d.checkpoints
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.warming[root] {
		return
	}
	if c.warming == nil {
		c.warming = map[string]bool{}
	}
	c.warming[root] = d.goTracked(func() {
		ctx, cancel := context.WithTimeout(d.ctx, checkpointWarmTimeout)
		defer cancel()
		if err := c.index.Warm(ctx, root); err != nil && d.ctx.Err() == nil {
			LogBasic("The checkpoints of %s were not read to the end: %v", root, err)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.warming, root)
	})
}

func (d *Daemon) checkpointRetention() worktree.CheckpointRetention {
	cfg := d.checkpoints.config.Load()
	if cfg == nil {
		cfg = &config.CheckpointsConfig{}
	}
	days, limit := cfg.ClosedRetention()
	return worktree.CheckpointRetention{Days: days, Limit: limit}
}

func (d *Daemon) rememberCheckpointRoot(window, root string) {
	c := &d.checkpoints
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.roots == nil {
		c.roots = map[string]map[string]bool{}
	}
	if c.roots[window] == nil {
		c.roots[window] = map[string]bool{}
	}
	c.roots[window][root] = true
}

func (d *Daemon) closeCheckpoints(window string) {
	c := &d.checkpoints
	c.mu.Lock()
	job := c.due[window]
	known := len(c.roots[window]) != 0
	c.mu.Unlock()
	if !known && job == nil {
		return
	}
	d.goTracked(func() {
		if job != nil {
			select {
			case <-job.done:
			case <-d.ctx.Done():
				return
			}
		}
		c.mu.Lock()
		roots := c.roots[window]
		delete(c.roots, window)
		c.mu.Unlock()
		for root := range roots {
			d.maintainCheckpoints(root, window)
		}
	})
}

func (d *Daemon) maintainCheckpoints(root, window string) {
	c := &d.checkpoints
	c.archiveMu.Lock()
	defer c.archiveMu.Unlock()
	if d.ctx.Err() != nil {
		return
	}
	live := map[string]bool{}
	for _, s := range d.manager.AllSessions() {
		maps.Copy(live, s.liveWindowIDs())
	}
	if live[window] {
		return
	}
	policy := d.checkpointRetention()
	ctx, cancel := context.WithTimeout(d.ctx, checkpointTimeout)
	defer cancel()
	for attempt := 0; attempt < 3; attempt++ {
		moved, expired, err := worktree.ArchiveCheckpoints(ctx, root, window, live, policy, time.Now())
		if expired > 0 || moved > 0 {
			LogBasic("Archived %d checkpoints in %s. Removed %d expired checkpoints.", moved, root, expired)
		}
		if err == nil || ctx.Err() != nil {
			return
		}
		if attempt == 2 {
			LogBasic("Could not update the checkpoint archive in %s. Check the repository and retry. %v", root, err)
		}
	}
}
