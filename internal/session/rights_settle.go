package session

import (
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// HeldUnder is what holds the grants of a pane or a task card down, apart from
// the panes that its record names. Panes are the panes above a pane that
// closed, Links the links that the start came over, and Most is what the panes
// that closed held last. Follows says that the person set the pane to no more
// than these gave, so it still loses what they lose.
type HeldUnder struct {
	Panes   []string   `json:"panes,omitempty"`
	Links   []OverLink `json:"links,omitempty"`
	Most    []string   `json:"most,omitempty"`
	Follows bool       `json:"follows,omitempty"`
}

// OverLink is a link from another machine that a pane or a card was started
// over. Machine and Pinned come from the link, and Pair is a digest of its
// pairing. Gives is what the link gave when tuios last looked. Raised says that
// the person gave more than the link, so only a narrower link counts.
type OverLink struct {
	Machine string   `json:"machine,omitempty"`
	Pinned  bool     `json:"pinned,omitempty"`
	Pair    string   `json:"pair,omitempty"`
	Gives   []string `json:"gives,omitempty"`
	Raised  bool     `json:"raised,omitempty"`
}

func (l OverLink) same(o OverLink) bool {
	return l.Machine == o.Machine && l.Pinned == o.Pinned && l.Pair == o.Pair
}

func (cs *connState) overLink() OverLink {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return OverLink{Machine: cs.linkPeer, Pinned: cs.linkPinned, Pair: pairDigest(cs.linkPair)}
}

func (d *Daemon) linkGives(l OverLink) Grants {
	if l.Pinned && l.Machine != "" && d.pinCheck(l.Machine, func(pair string) bool { return pairDigest(pair) == l.Pair }) != pinOK {
		return 0
	}
	var hosts linkPolicyTable
	if t := d.linkPolicies.Load(); t != nil {
		hosts = *t
	}
	return linkMost(config.LinkPolicyFor(hosts, l.Machine))
}

func (u *HeldUnder) join(o HeldUnder) (changed bool) {
	for _, id := range o.Panes {
		if !slices.Contains(u.Panes, id) {
			u.Panes, changed = append(slices.Clone(u.Panes), id), true
		}
	}
	for _, l := range o.Links {
		if !slices.ContainsFunc(u.Links, l.same) {
			u.Links, changed = append(slices.Clone(u.Links), l), true
		}
	}
	if most := savedGrants(o.Most); most != nil {
		if was := savedGrants(u.Most); was == nil || !most.Covers(*was) {
			if was != nil {
				most = new(bothGrant(*was, *most))
			}
			u.Most, changed = grantNamesPtr(most), true
		}
	}
	return changed
}

func (u HeldUnder) saved() *HeldUnder {
	if u.Panes == nil && u.Links == nil && u.Most == nil && !u.Follows {
		return nil
	}
	return &u
}

func (u *HeldUnder) value() HeldUnder {
	if u == nil {
		return HeldUnder{}
	}
	return *u
}

const (
	closedStands = 15 * time.Minute
	asleepStands = 24 * time.Hour
)

type savedRights struct {
	grants []string
	by     string
	under  *HeldUnder
	from   *TaskFrom
}

func rightsOf(w *WindowState) savedRights {
	return savedRights{grants: w.Grants, by: w.GrantsBy, under: w.Under}
}

type rightsCut struct {
	session, window string
	was, now        Grants
}

func (c rightsCut) String() string {
	return shortWindowID(c.window) + " in " + c.session + " (" + (c.was.expand() &^ c.now.expand() &^ GrantUI).String() + ")"
}

type standing struct {
	sess         *Session
	window, card string
	parents      []string
	under        HeldUnder
	held, before Grants
	read         savedRights
	explicit     bool
	person       bool
	child        bool
	closed       time.Time
	cut, moved   bool
}

func grantsStay(by string) bool { return by == grantsByPerson || by == grantsByBefore }

func (st *SessionState) keepOldGrants() {
	if st.SaysGrantsBy {
		return
	}
	for i := range st.Windows {
		if w := &st.Windows[i]; w.GrantsBy == "" && w.Host == "" {
			w.GrantsBy = grantsByBefore
		}
	}
}

func (n *standing) above() []string { return append(slices.Clone(n.parents), n.under.Panes...) }

func (n *standing) keepTo(most Grants) bool {
	if most.Covers(n.held) {
		return false
	}
	n.held, n.explicit, n.cut = bothGrant(n.held, most), true, true
	return true
}

func (n *standing) lose(lost Grants) {
	if n.held.expand()&lost == 0 {
		return
	}
	n.held, n.explicit, n.cut = n.held.expand()&^lost&^(GrantAdmin|GrantUI), true, true
}

func cardStanding(sess *Session, id string) string { return "card\x00" + sess.ID + "\x00" + id }

func (d *Daemon) windowStanding(sess *Session, w *WindowState) *standing {
	n := &standing{sess: sess, window: w.ID, parents: parentsOf(*w, d.creatorOf(w.ID)), under: w.Under.value(), read: rightsOf(w)}
	n.person = grantsStay(w.GrantsBy) && !n.under.Follows
	n.child = w.AgentLink != nil || w.LinkLead != nil
	if l := w.LinkLead; l != nil && l.Stated {
		n.moved = n.under.join(HeldUnder{Links: []OverLink{{Machine: l.Machine, Pinned: l.Pinned, Pair: l.Pair}}})
	}
	table, saved := d.manager.grants, savedGrants(w.Grants)
	n.held, n.explicit = table.base(w.ID)
	if _, runs := table.lookup(w.ID); !runs && saved != nil {
		n.held, n.explicit = *saved, true
	}
	n.cut, n.before = n.explicit && (saved == nil || *saved != n.held), n.held
	return n
}

func (d *Daemon) readStandings(sess *Session, into map[string]*standing) {
	sess.stateMu.RLock()
	defer sess.stateMu.RUnlock()
	if sess.state == nil {
		return
	}
	for i := range sess.state.Windows {
		if w := &sess.state.Windows[i]; w.Host == "" {
			into[w.ID] = d.windowStanding(sess, w)
		}
	}
	for i := range sess.state.Tasks {
		tk := &sess.state.Tasks[i]
		if f := tk.from(); f != nil {
			into[cardStanding(sess, tk.ID)] = tk.standing(sess, f)
		}
	}
}

func (tk *TaskState) standing(sess *Session, f *TaskFrom) *standing {
	n := &standing{sess: sess, card: tk.ID, under: f.Under.value(), held: f.most(), before: f.most(), explicit: true, read: savedRights{from: tk.From}}
	if f.Window != "" {
		n.parents = []string{f.Window}
	}
	return n
}

func (d *Daemon) settle() {
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	d.settleLocked()
}

func (d *Daemon) settleSoon() {
	if d.ctx.Err() == nil && d.settleWaits.CompareAndSwap(false, true) {
		d.goTracked(func() {
			d.settleWaits.Store(false)
			d.settle()
		})
	}
}

func (d *Daemon) settleLocked() (cuts []rightsCut) {
	for range 8 {
		more, stale := d.settleOnce()
		cuts = append(cuts, more...)
		if !stale {
			return cuts
		}
	}
	d.settleSoon()
	return cuts
}

func (d *Daemon) settleOnce() (cuts []rightsCut, stale bool) {
	was, now := d.knownLocked(), map[string]*standing{}
	running := map[string]bool{}
	for _, sess := range d.manager.AllSessions() {
		running[sess.ID] = true
		if !sess.restoring.Load() {
			d.readStandings(sess, now)
		}
	}
	for id, n := range was {
		if in := now[id]; in != nil {
			in.moved = in.under.join(n.under) || in.moved
			continue
		}
		n.cut, n.moved = false, false
		if d.births.has(id) {
			if _, runs := d.manager.grants.lookup(id); runs {
				n.held, n.explicit = d.manager.grants.base(id)
			}
			now[id] = n
			continue
		}
		if n.closed.IsZero() {
			n.closed = time.Now()
			if n.sess != nil && !running[n.sess.ID] {
				d.expectBack(n, time.Now().Add(asleepStands))
			}
		}
		if time.Since(n.closed) < closedStands || d.mayComeBack(id) {
			now[id] = n
		}
	}
	for _, n := range now {
		n.takeOver(now)
	}
	rules := d.manager.grants.rules()
	for _, n := range now {
		d.keepToLinks(n)
		if n.person {
			continue
		}
		if most := savedGrants(n.under.Most); most != nil {
			n.keepTo(*most)
		}
		if n.child && !n.explicit && rules.limitsAgents() && !d.configUnread.Load() {
			n.keepTo(rules.child)
		}
	}
	for again := true; again; {
		again = false
		for _, n := range now {
			if n.person {
				continue
			}
			for _, id := range n.above() {
				if up := now[id]; up != nil && n.keepTo(up.held) {
					again = true
				}
			}
		}
	}
	d.standings = now
	d.cuts.keep(func(sess *Session) bool { return running[sess.ID] })
	changed := map[*Session][]*standing{}
	for _, n := range now {
		if n.cut && n.window != "" {
			d.manager.grants.set(n.window, &n.held)
		}
		if (n.cut || n.moved) && n.sess != nil && n.closed.IsZero() {
			changed[n.sess] = append(changed[n.sess], n)
		}
	}
	for sess, ns := range changed {
		for _, n := range ns {
			if n.window != "" && !n.held.Covers(n.before) {
				cuts = append(cuts, rightsCut{sess.Name(), n.window, n.before, n.held})
			}
		}
		stale = sess.saveStandings(ns) || stale
		d.cuts.note(sess)
	}
	d.saveClosedLocked()
	sortx.SortFunc(cuts, func(a, b rightsCut) int { return strings.Compare(a.session+a.window, b.session+b.window) })
	return cuts, stale
}

func (n *standing) takeOver(all map[string]*standing) {
	for i := 0; i < len(n.parents)+len(n.under.Panes); i++ {
		up := all[n.above()[i]]
		if up == nil || up == n || up.closed.IsZero() {
			continue
		}
		over := HeldUnder{Most: grantNamesPtr(&up.held), Links: slices.Clone(up.under.Links)}
		if up.person {
			for i := range over.Links {
				over.Links[i].Raised = true
			}
		} else {
			over.Panes = up.above()
		}
		n.moved = n.under.join(over) || n.moved
	}
}

func (d *Daemon) keepToLinks(n *standing) {
	if d.configUnread.Load() {
		return
	}
	for i, l := range n.under.Links {
		gives, last := d.linkGives(l), savedGrants(l.Gives)
		if !n.person && !l.Raised {
			n.keepTo(gives)
		} else if last != nil {
			n.lose(last.expand() &^ gives.expand())
		}
		if last == nil || *last != gives {
			n.under.Links = slices.Clone(n.under.Links)
			n.under.Links[i].Gives, n.moved = grantNamesPtr(&gives), true
		}
	}
}

func (d *Daemon) capsOver(n *standing) (caps []Grants) {
	for _, id := range n.above() {
		if _, runs := d.manager.grants.lookup(id); runs {
			held, _ := d.manager.grants.base(id)
			caps = append(caps, held)
		} else if up := d.knownLocked()[id]; up != nil {
			caps = append(caps, up.held)
		}
	}
	for _, l := range n.under.Links {
		switch last := savedGrants(l.Gives); {
		case l.Raised:
		case !d.configUnread.Load():
			caps = append(caps, d.linkGives(l))
		case last != nil:
			caps = append(caps, *last)
		}
	}
	if most := savedGrants(n.under.Most); most != nil {
		caps = append(caps, *most)
	}
	return caps
}

func (s *Session) saveStandings(ns []*standing) (stale bool) {
	_ = s.mutateState(func(st *SessionState) error {
		for _, n := range ns {
			for i := range st.Windows {
				w := &st.Windows[i]
				if n.window == "" || w.ID != n.window {
					continue
				}
				if !reflect.DeepEqual(rightsOf(w), n.read) {
					stale = true
					continue
				}
				w.Under = n.under.saved()
				if n.cut {
					w.Grants = grantNamesPtr(&n.held)
					if !n.person {
						w.GrantsBy = grantsByOpener
					}
				}
			}
			for i := range st.Tasks {
				tk := &st.Tasks[i]
				if n.card == "" || tk.ID != n.card {
					continue
				}
				if !reflect.DeepEqual(tk.From, n.read.from) {
					stale = true
					continue
				}
				if f := tk.from(); f != nil {
					next := *f
					next.Grants, next.Under = grantNamesPtr(&n.held), n.under.saved()
					tk.From = &next
				}
			}
		}
		return nil
	})
	return stale
}
