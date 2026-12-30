package phone

import (
	"maps"
	"slices"
	"strings"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type sessionList struct {
	at   time.Time
	rows []dc.SessionRow
}

func (l sessionList) same(o sessionList) bool {
	return !l.at.IsZero() && l.at.Equal(o.at) && slices.EqualFunc(l.rows, o.rows, func(x, y dc.SessionRow) bool { return x.ID == y.ID && x.Name == y.Name })
}

func (a *App) followNames() {
	for i := range a.snap.Machines {
		m := &a.snap.Machines[i]
		now := sessionList{m.State.Refreshed, m.State.Sessions}
		if !m.Up() || !m.State.Fresh() || now.same(a.known.lists[m.Name]) {
			continue
		}
		if a.known.lists == nil {
			a.known.lists = map[string]sessionList{}
		}
		a.known.lists[m.Name] = now
		names := map[string]string{}
		for k, st := range a.known.all {
			if st.at.Machine != m.Name {
				continue
			}
			switch name := a.whereIs(st); {
			case name == "" && st.id != "":
				st.over = true
				delete(a.known.all, k)
				if last := &a.known.last; last.Machine == st.at.Machine && last.Session == st.at.Session {
					*last = Route{}
				}
			case name != "" && name != st.at.Session:
				names[st.at.Session] = name
			}
		}
		windows := map[string]string{}
		for _, ag := range m.State.Agents {
			if ag.Host == "" && ag.Window != "" {
				windows[ag.Window] = ag.Session
			}
		}
		if len(names) > 0 || len(windows) > 0 {
			a.loadTalks()
		}
		a.moveSessions(m.Name, func(session, window string) string {
			if at := windows[window]; at != "" {
				if st := a.known.all[Route{Machine: m.Name, Session: session}.key()]; st != nil && st.was == at {
					return session
				}
				return at
			}
			if name := names[session]; name != "" {
				return name
			}
			return session
		})
	}
}

func (a *App) moveSessions(machine string, now func(session, window string) string) {
	key := func(k string) string {
		for _, kind := range []string{talkDraft, replyMark, pageDraft, ""} {
			rest, ok := strings.CutPrefix(k, kind+machine+"\x00")
			if !ok {
				continue
			}
			p := strings.SplitN(rest, "\x00", 3)
			if len(p) > 1 {
				p[0] = now(p[0], p[1])
			}
			return kind + machine + "\x00" + strings.Join(p, "\x00")
		}
		return k
	}
	stages := make(map[string]*stage, len(a.known.all))
	for k, st := range a.known.all {
		if name := now(st.at.Session, ""); st.at.Machine == machine && name != st.at.Session {
			st.was, st.at.Session, st.at.Title = st.at.Session, name, name
			k = st.at.key()
		} else if stages[k] != nil {
			continue
		}
		stages[k] = st
	}
	a.known.all = stages
	a.known.gone = moved(a.known.gone, key)
	if last := a.known.last; last.Machine == machine && last.Session != "" {
		last.Session = now(last.Session, "")
		a.usedNow(last)
	}
	for i := range a.places {
		if p := &a.places[i]; p.Machine == machine && p.Session != "" {
			was := p.Session
			if p.Session = now(was, p.Window); p.Title == was {
				p.Title = p.Session
			}
		}
	}
	for _, u := range a.out.records() {
		if name := now(u.Session, u.Window); u.Machine == machine && name != u.Session {
			_ = a.out.change(u.ID, func(u *Unsent) { u.Session = name })
		}
	}
	a.moveDrafts(key)
	for k, t := range maps.Clone(a.talks) {
		if to := key(k); to != k {
			t.r.Session = now(t.r.Session, t.r.Window)
			delete(a.talks, k)
			a.talks[to] = t
		}
	}
	a.attach, a.asks, a.form.logs = moved(a.attach, key), moved(a.asks, key), moved(a.form.logs, key)
	texts := make(map[queuedKey]queuedText, len(a.sends.texts))
	for k, t := range a.sends.texts {
		texts[queuedKey{key(k.talk), k.id}] = t
	}
	a.sends.texts = texts
	saved := false
	for i := range a.savedTalks {
		if s := &a.savedTalks[i]; s.Machine == machine {
			name := now(s.Session, s.Window)
			saved = saved || name != s.Session
			s.Session = name
		}
	}
	if saved {
		a.writeTalks()
	}
}

func (a *App) routeNow(r Route) Route {
	if m := a.machineOf(r.Machine); m != nil && r.Window != "" {
		for _, ag := range m.State.Agents {
			if ag.Host == "" && ag.Window == r.Window {
				r.Session = ag.Session
			}
		}
	}
	return r
}

func (a *App) moveDrafts(key func(string) string) {
	some := false
	for k, d := range maps.Clone(a.drafts) {
		to := key(k)
		if to == k {
			continue
		}
		some = true
		delete(a.drafts, k)
		if there := a.drafts[to]; there != nil {
			d.Set(joinWords(d.Peek(), there.Peek()))
		}
		a.drafts[to] = d
	}
	a.flying = moved(a.flying, key)
	if some {
		a.keepDrafts()
	}
}
