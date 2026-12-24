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
	if !want.pane.Covers(cur.pane) {
		bounds := map[string]Grants{}
		for _, id := range d.manager.grants.onDefault() {
			bounds[id] = want.pane
		}
		d.clampChildrenLocked(bounds)
	}
	d.birthMu.Unlock()
	d.recordLimits()
	if waits {
		logPrintf("A change of [agents.permissions], agents.max_depth or [worktree] path in the file gives panes more than before. It waits for tuios config apply from outside tuios, or a daemon restart. Panes on the default hold %s.", want.pane.String())
	}
}

func (d *Daemon) clampChildrenLocked(bounds map[string]Grants) {
	type pane struct {
		sess *Session
		id   string
		last *Grants
	}
	kids := map[string][]pane{}
	for _, s := range d.manager.AllSessions() {
		for _, w := range s.GetState().Windows {
			if w.Host != "" || w.GrantsBy == grantsByPerson {
				continue
			}
			for _, by := range parentsOf(w, d.creatorOf(w.ID)) {
				kids[by] = append(kids[by], pane{s, w.ID, savedGrants(w.Grants)})
			}
		}
	}
	for id, parents := range d.births.openers() {
		for _, by := range parents {
			kids[by] = append(kids[by], pane{nil, id, nil})
		}
	}
	queue := make([]string, 0, len(bounds))
	for id := range bounds {
		queue = append(queue, id)
	}
	for i := 0; i < len(queue); i++ {
		from := queue[i]
		for _, k := range kids[from] {
			held, _ := d.manager.grants.base(k.id)
			if _, runs := d.manager.grants.lookup(k.id); !runs && k.last != nil {
				held = *k.last
				if b, cut := bounds[k.id]; cut {
					held = bothGrant(held, b)
				}
			}
			if !bounds[from].Covers(held) {
				held = bothGrant(held, bounds[from])
				if d.manager.grants.set(k.id, &held); k.sess != nil {
					k.sess.saveCutGrants(k.id, held)
				}
			}
			if b, ok := bounds[k.id]; !ok || !held.Covers(b) {
				bounds[k.id] = held
				queue = append(queue, k.id)
			}
		}
	}
}

func (s *Session) saveCutGrants(window string, g Grants) {
	_ = s.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			if st.Windows[i].ID == window {
				st.Windows[i].Grants, st.Windows[i].GrantsBy = grantNamesPtr(&g), grantsByOpener
			}
		}
		return nil
	})
}
