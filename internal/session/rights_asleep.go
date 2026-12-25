package session

import (
	"bytes"
	"os"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type savedStanding struct {
	Held    []string   `json:"held"`
	Person  bool       `json:"person,omitempty"`
	Parents []string   `json:"parents,omitempty"`
	Under   *HeldUnder `json:"under,omitempty"`
	Closed  int64      `json:"closed,omitempty"`
	Until   int64      `json:"until,omitempty"`
}

func closedStandingsPath() string {
	return filepath.Join(getResurrectionDir(), "grants", "closed.json")
}

func (d *Daemon) knownLocked() map[string]*standing {
	if d.standings != nil {
		return d.standings
	}
	d.standings = map[string]*standing{}
	data, err := os.ReadFile(closedStandingsPath())
	if err != nil {
		return d.standings
	}
	var saved map[string]savedStanding
	if err := jsonx.Unmarshal(data, &saved); err != nil {
		LogError("The file with the grants of closed panes cannot be read, so tuios starts a new one: %v", err)
		return d.standings
	}
	d.closedData = data
	for id, s := range saved {
		held := savedGrants(append([]string{}, s.Held...))
		d.standings[id] = &standing{window: id, parents: s.Parents, under: s.Under.value(), held: *held, before: *held, explicit: true, person: s.Person}
		if s.Closed != 0 {
			d.standings[id].closed = time.Unix(0, s.Closed)
		}
		until := time.Time{}
		if s.Until != 0 {
			until = time.Unix(0, s.Until)
		}
		d.noteAsleep(id, until)
	}
	return d.standings
}

func (d *Daemon) noteAsleep(id string, until time.Time) {
	if d.asleep == nil {
		d.asleep = map[string]time.Time{}
	}
	if was, ok := d.asleep[id]; !ok || !was.IsZero() {
		d.asleep[id] = until
	}
}

func (d *Daemon) expectBack(n *standing, until time.Time) {
	for _, id := range n.above() {
		d.noteAsleep(id, until)
	}
}

func (d *Daemon) mayComeBack(id string) bool {
	until, ok := d.asleep[id]
	if ok && !until.IsZero() && time.Now().After(until) {
		delete(d.asleep, id)
		return false
	}
	return ok
}

func (d *Daemon) saveClosedLocked() {
	saved, opener := map[string]savedStanding{}, map[string]bool{}
	for _, n := range d.standings {
		for _, id := range n.above() {
			opener[id] = true
		}
	}
	for id, n := range d.standings {
		until, asleep := d.asleep[id]
		if n.window == "" || !asleep && (n.closed.IsZero() || !opener[id]) {
			continue
		}
		s := savedStanding{Held: n.held.Names(), Person: n.person, Parents: n.parents, Under: n.under.saved()}
		if !n.closed.IsZero() {
			s.Closed = n.closed.UnixNano()
		}
		if !asleep {
			until = n.closed.Add(closedStands)
		}
		if !until.IsZero() {
			s.Until = until.UnixNano()
		}
		saved[id] = s
	}
	if len(saved) == 0 && d.closedData == nil {
		return
	}
	data, err := jsonx.Marshal(saved)
	if err != nil {
		LogError("The grants of closed panes were not saved: %v", err)
		return
	}
	if !bytes.Equal(data, d.closedData) {
		d.closedData = data
		d.closedFile.save(closedStandingsPath(), data)
	}
}

func (d *Daemon) asleepStanding(sess *Session, w *WindowState) *standing {
	n := d.windowStanding(sess, w)
	if held := savedGrants(w.Grants); held != nil {
		n.keepTo(*held)
	}
	return n
}

func (d *Daemon) readSleepingSessions() {
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	known := d.knownLocked()
	names, err := ListResurrectableSessions()
	all, wanted := err == nil, map[string]bool{}
	for _, name := range names {
		if d.manager.GetSession(name) != nil {
			continue
		}
		state, err := LoadResurrectionState(name)
		if err != nil {
			all = false
			continue
		}
		var asleep []*standing
		for i := range state.Windows {
			w := &state.Windows[i]
			n := d.asleepStanding(nil, w)
			n.closed = time.Now()
			if was := known[w.ID]; was == nil {
				known[w.ID] = n
			} else {
				was.keepTo(n.held)
			}
			asleep = append(asleep, n)
		}
		for i := range state.Tasks {
			if f := state.Tasks[i].from(); f != nil {
				asleep = append(asleep, state.Tasks[i].standing(nil, f))
			}
		}
		for _, n := range asleep {
			for _, id := range n.above() {
				wanted[id] = true
			}
			d.expectBack(n, time.Time{})
		}
	}
	for id, until := range d.asleep {
		if all && until.IsZero() && !wanted[id] {
			delete(d.asleep, id)
		}
	}
}
