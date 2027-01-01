package daemonclient

import (
	"context"
	"slices"
	"strings"
)

const (
	readsAtOnce  = 4
	startsAtOnce = 2
	keepFree     = 2
)

var readVerbs = []string{
	"agent-activity", "agent-readiness", "agent-transcript", "capture-pane", "checkpoint-diff",
	"file-find", "file-list", "file-preview", "file-read", "file-stat", "get-approval", "get-task",
	"layout-tree", "pane-usage", "peek-prompt", "review-diff", "session-info",
}

func (r *Remote) turn(verb string) chan struct{} {
	switch {
	case strings.HasPrefix(verb, "list-"), slices.Contains(readVerbs, verb):
		return r.reads
	case verb == "start-agent", verb == "new-worktree":
		return r.starts
	}
	return r.order
}

func (r *Remote) take(apart bool) (*VerbClient, error) {
	if !apart {
		r.dropStale()
	}
	r.mu.Lock()
	vc := r.main
	if apart {
		vc = nil
	}
	if n := len(r.free); vc == nil && n > 0 {
		vc, r.free = r.free[n-1], r.free[:n-1]
	}
	r.mu.Unlock()
	if vc == nil {
		ctx, cancel := context.WithTimeout(context.Background(), remoteDialTimeout)
		defer cancel()
		var err error
		if vc, err = r.dial(ctx, false); err != nil {
			return nil, err
		}
	}
	if !apart {
		r.mu.Lock()
		r.main = vc
		r.mu.Unlock()
	}
	return vc, nil
}

func (r *Remote) give(vc *VerbClient, apart bool) string {
	run := ""
	if d := vc.Daemon(); d != nil {
		run = d.Instance
	}
	r.mu.Lock()
	r.run = run
	over := apart && len(r.free) >= keepFree
	if apart && !over {
		r.free = append(r.free, vc)
	}
	r.mu.Unlock()
	if over {
		_ = vc.Close()
	}
	return run
}

func (r *Remote) lost() {
	r.mu.Lock()
	free := r.free
	r.free, r.run, r.stale = nil, "", r.main != nil
	r.mu.Unlock()
	for _, vc := range free {
		_ = vc.Close()
	}
}

func (r *Remote) dropStale() {
	r.mu.Lock()
	var old *VerbClient
	if r.stale {
		old, r.main, r.stale = r.main, nil, false
	}
	r.mu.Unlock()
	_ = old.Close()
}
