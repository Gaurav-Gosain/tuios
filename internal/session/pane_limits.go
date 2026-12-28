package session

import (
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type paneRules struct {
	strict   bool
	pane     Grants
	child    Grants
	unplaced Grants
}

type paneLimits struct {
	paneRules
	depth    int
	worktree string
}

func rulesOf(r config.ResolvedPermissions) paneRules {
	named := grantsFromNames(r.Grants)
	switch {
	case r.Strict:
		return paneRules{strict: true, pane: named, child: named, unplaced: named}
	case r.Open:
		return paneRules{pane: GrantAdmin, child: GrantAdmin, unplaced: named}
	}
	return paneRules{pane: GrantAdmin, child: agentChildGrants, unplaced: named}
}

func bothGrant(a, b Grants) Grants {
	switch {
	case b.Covers(a):
		return a
	case a.Covers(b):
		return b
	}
	return a.expand() & b.expand()
}

func (cur paneLimits) narrow(want paneLimits) (next paneLimits, waits bool) {
	next = paneLimits{paneRules{
		strict:   cur.strict || want.strict,
		pane:     bothGrant(cur.pane, want.pane),
		child:    bothGrant(cur.child, want.child),
		unplaced: bothGrant(cur.unplaced, want.unplaced),
	}, want.depth, want.worktree}
	waits = !cur.pane.Covers(want.pane) || !cur.child.Covers(want.child) || !cur.unplaced.Covers(want.unplaced)
	if cur.depth > 0 && (want.depth <= 0 || want.depth > cur.depth) {
		next.depth, waits = cur.depth, true
	}
	if want.worktree != "" && want.worktree != cur.worktree {
		next.worktree, waits = cur.worktree, true
	}
	if !waits {
		return want, false
	}
	return next, true
}

func (d *Daemon) limitsInForce() paneLimits {
	return paneLimits{d.manager.grants.rules(), int(d.agentMaxDepth.Load()), d.worktreeTemplate()}
}

func (d *Daemon) setLimits(l paneLimits) {
	d.manager.grants.policy.Store(&l.paneRules)
	d.setAgentMaxDepth(l.depth)
	d.SetWorktreePath(l.worktree)
}

func configLimits(cfg *config.UserConfig) paneLimits {
	return paneLimits{rulesOf(cfg.Agents.Permissions.Resolve()), clampMaxDepth(cfg.Agents.MaxDepth), cfg.Worktree.Path}
}

func (d *Daemon) proposeLimits(want paneLimits, byPerson bool) {
	d.birthMu.Lock()
	cur, waits := d.limitsInForce(), false
	if !byPerson {
		want, waits = cur.narrow(want)
	}
	d.setLimits(want)
	d.limitsWaiting.Store(waits)
	d.settleLocked()
	d.birthMu.Unlock()
	d.recordLimits()
	if waits {
		logPrintf("A change of [agents.permissions], agents.max_depth or [worktree] path in the file gives panes more than before. It waits for tuios config apply from outside tuios, or a daemon restart. Panes on the default hold %s.", want.pane.String())
	}
}
