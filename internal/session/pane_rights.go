package session

import (
	"slices"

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
		n, w, live := d.standingAgain(sess, w)
		ask := birthAsk{}
		if n.explicit {
			ask.asked = &n.held
		}
		if w.GrantsBy != grantsByPerson {
			ask.caps = d.capsOver(n)
		}
		table.add(w.ID, ptyID, sess.Name(), table.rules().rights(ask))
		if live {
			d.settleLocked()
		}
		return nil
	}
}

func (d *Daemon) standingAgain(sess *Session, w WindowState) (*standing, WindowState, bool) {
	sess.stateMu.RLock()
	now, live := findWindowState(sess.state, w.ID)
	if live {
		w = now
	}
	sess.stateMu.RUnlock()
	return d.asleepStanding(sess, &w), w, live
}

func (d *Daemon) settleRestored(sess *Session, saved, kept []WindowState) {
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	sess.restoring.Store(false)
	known := d.knownLocked()
	for i := range saved {
		if w := &saved[i]; w.Host == "" && !hasWindow(kept, w.ID) {
			known[w.ID] = d.asleepStanding(sess, w)
		}
	}
	d.settleLocked()
}
