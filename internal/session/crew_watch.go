package session

import (
	"reflect"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

const crewInterval = 2 * time.Second

type crewWatch struct {
	single *Session
	last   CrewMap
}

func (e CrewEvent) sameInteraction(other CrewEvent) bool {
	e.Session = other.Session
	return e == other
}

func (w *crewWatch) changes(now CrewMap) CrewMap {
	delta := CrewMap{Type: "crew_delta", Host: now.Host, Untrusted: true, Agents: []CrewAgent{}, Events: []CrewEvent{}}
	prev := make(map[string]int, len(w.last.Agents))
	for i := range w.last.Agents {
		a := &w.last.Agents[i]
		prev[a.Window] = i
	}
	for i := range now.Agents {
		a := &now.Agents[i]
		if j, ok := prev[a.Window]; !ok || !reflect.DeepEqual(a, &w.last.Agents[j]) {
			delta.Agents = append(delta.Agents, *a)
		}
		delete(prev, a.Window)
	}
	for id := range prev {
		delta.Removed = append(delta.Removed, id)
	}
	old := w.last.Events
	for _, e := range now.Events {
		if e.At < w.last.eventFloor[e.sessionID] {
			continue
		}
		for len(old) > 0 && old[0].At < e.At {
			old = old[1:]
		}
		i := 0
		for i < len(old) && old[i].At == e.At && !e.sameInteraction(old[i]) {
			i++
		}
		if i == len(old) || old[i].At != e.At {
			delta.Events = append(delta.Events, e)
		}
	}
	var last int64
	if len(w.last.Samples) > 0 {
		last = w.last.Samples[len(w.last.Samples)-1].At
	}
	for _, p := range now.Samples {
		if p.At > last {
			delta.Samples = append(delta.Samples, p)
		}
	}
	w.last = now
	return delta
}

func (d *Daemon) streamCrew(cs *connState, sub *eventSub) {
	w := sub.crew
	timer := time.NewTimer(crewInterval)
	defer timer.Stop()
	for {
		select {
		case <-cs.done:
			return
		case <-sub.stop:
			return
		case <-d.ctx.Done():
			return
		case <-sub.access.changes():
			if d.endStream(cs, sub) {
				return
			}
			continue
		case <-timer.C:
		}
		rights := d.manager.rights.n.Load()
		if closed(sub.stop) || d.endStream(cs, sub) {
			return
		}
		if d.agentsOff.Load() {
			d.finishStream(cs, ErrVerbAgentsDisabled, config.AgentsOffVerbMessage)
			return
		}
		if w.single != nil && d.manager.GetSessionByID(w.single.ID) != w.single {
			d.finishStream(cs, "session_closed", "The session ended. Open the map for another session.")
			return
		}
		now := d.crewSnapshot(cs, w.single)
		timer.Reset(crewInterval)
		if rights != d.manager.rights.n.Load() || closed(sub.stop) {
			continue
		}
		change := w.changes(now)
		if len(change.Agents)+len(change.Events)+len(change.Removed)+len(change.Samples) != 0 {
			line, err := appendJSONLine(nil, change)
			if err == nil {
				err = writeStreamLine(cs, line)
			}
			if err != nil {
				cs.drop()
				return
			}
		}
	}
}
