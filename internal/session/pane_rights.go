package session

import (
	"slices"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type bornRights struct{ held *Grants }

type birthAsk struct {
	asked   *Grants
	agent   bool
	byAgent bool
	caps    []Grants
}

func (r paneRules) limitsAgents() bool { return !r.child.Covers(r.pane) }

func (r paneRules) rights(b birthAsk) bornRights {
	want := b.asked
	if want == nil && b.agent && b.byAgent && r.limitsAgents() {
		want = new(r.child)
	}
	for _, most := range b.caps {
		switch {
		case want != nil:
			want = new(bothGrant(*want, most) &^ GrantUI)
		case !most.Covers(r.pane):
			want = new(r.pane.expand() & most.expand() &^ GrantUI)
		}
	}
	return bornRights{want}
}

type paneParent struct {
	window string
	held   *atomic.Pointer[Grants]
}

func (t *paneGrantTable) parent(window string) paneParent {
	return paneParent{window, t.held(window)}
}

func (t *paneGrantTable) mostOf(parents []paneParent) (caps []Grants) {
	for _, p := range parents {
		if p.held == nil {
			continue
		}
		most := t.defaults()
		if g := p.held.Load(); g != nil {
			most = *g
		}
		caps = append(caps, most)
	}
	return caps
}

func linkMost(p config.LinkPolicy) Grants {
	if p.Allows(config.LinkAllowList, config.LinkAllowWrite, config.LinkAllowMail, config.LinkAllowOpen, config.LinkAllowFiles) {
		return GrantAdmin
	}
	var most Grants
	for name, g := range map[string]Grants{
		config.LinkAllowList:  GrantRead,
		config.LinkAllowWrite: GrantWrite | GrantTask,
		config.LinkAllowMail:  GrantMail,
		config.LinkAllowOpen:  GrantFan,
		config.LinkAllowFiles: GrantFiles,
	} {
		if p.Allows(name) {
			most |= g
		}
	}
	return most
}

func parentsOf(w WindowState, creator string) (ids []string) {
	if w.StartedBy != nil {
		ids = append(ids, w.StartedBy.Window)
	}
	for _, id := range []string{w.OpenedBy, creator} {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (d *Daemon) creatorOf(window string) string {
	by, _ := d.paneCreators.Load(window)
	id, _ := by.(string)
	return id
}

func (d *Daemon) bearAgain(sess *Session, w WindowState) func(ptyID, dir string) error {
	return func(ptyID, _ string) error {
		d.birthMu.Lock()
		defer d.birthMu.Unlock()
		table := d.manager.grants
		sess.stateMu.RLock()
		if now, ok := findWindowState(sess.state, w.ID); ok {
			w = now
		}
		sess.stateMu.RUnlock()
		ask := birthAsk{asked: savedGrants(w.Grants)}
		if e, ok := table.lookup(w.ID); ok {
			ask.asked = e.grants
		}
		if w.GrantsBy != grantsByPerson {
			var parents []paneParent
			for _, id := range parentsOf(w, d.creatorOf(w.ID)) {
				parents = append(parents, table.parent(id))
			}
			ask.caps = table.mostOf(parents)
		}
		table.add(w.ID, ptyID, sess.Name(), table.rules().rights(ask))
		return nil
	}
}

func (d *Daemon) clampRestored(sess *Session, windows []WindowState) {
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	bounds := map[string]Grants{}
	for _, w := range windows {
		if w.Host != "" {
			continue
		}
		held, explicit := d.manager.grants.base(w.ID)
		if was := savedGrants(w.Grants); explicit && (was == nil || *was != held) {
			sess.saveCutGrants(w.ID, held)
		}
		bounds[w.ID] = held
	}
	d.clampChildrenLocked(bounds)
}
