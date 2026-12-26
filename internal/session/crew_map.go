package session

import (
	"cmp"
	"encoding/json"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
)

// CrewMap is the view of one machine. Window IDs are local to that machine.
type CrewMap struct {
	Samples   []CrewSample `json:"samples,omitempty"`
	Removed   []string     `json:"removed,omitempty"`
	Type      string       `json:"type"`
	Host      string       `json:"host"`
	Reason    string       `json:"reason,omitempty"`
	Body      string       `json:"body,omitempty"`
	BootID    string       `json:"boot_id,omitempty"`
	Untrusted bool         `json:"untrusted"`
	Agents    []CrewAgent  `json:"agents,omitzero"`
	Events    []CrewEvent  `json:"events,omitzero"`

	eventFloor map[string]int64
}

// CrewAgent contains the stable fields of an agent card.
type CrewAgent struct {
	Session  string        `json:"session"`
	Window   string        `json:"window_id"`
	Name     string        `json:"name"`
	Harness  string        `json:"harness_id"`
	State    string        `json:"state"`
	Limited  bool          `json:"limited,omitempty"`
	Reason   string        `json:"reason,omitempty"`
	Since    int64         `json:"agent_state_at,omitempty"`
	Model    string        `json:"model,omitempty"`
	Message  string        `json:"message,omitempty"`
	Parent   *PaneRef      `json:"parent,omitempty"`
	Root     *PaneRef      `json:"root,omitempty"`
	LinkLead *LinkLead     `json:"link_lead,omitempty"`
	Work     string        `json:"task,omitempty"`
	Context  *agentContext `json:"context,omitempty"`
	Plan     string        `json:"plan,omitempty"`
	Cost     string        `json:"cost,omitempty"`
}

// CrewEvent describes a directed interaction. At is in Unix nanoseconds.
type CrewEvent struct {
	At       int64  `json:"at"`
	Session  string `json:"session"`
	Kind     string `json:"kind"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Title    string `json:"title,omitempty"`
	TaskID   string `json:"task_id,omitempty"`
	FromHost string `json:"from_host,omitempty"`
	ToHost   string `json:"to_host,omitempty"`

	sessionID string
}

const crewLimit = 128

type crewTrail struct {
	mu    sync.Mutex
	items []CrewEvent
	next  int
}

func (r *crewTrail) add(kind, from, to, title string) {
	r.push(CrewEvent{Kind: kind, From: from, To: to, Title: title})
}

func (r *crewTrail) push(e CrewEvent) {
	if e.At == 0 {
		e.At = time.Now().UnixNano()
	}
	e.Title = attentionText(e.Title, 96)
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.items) < crewLimit {
		r.items = append(r.items, e)
		return
	}
	r.items[r.next] = e
	r.next = (r.next + 1) % crewLimit
}

func (r *crewTrail) snapshot() []CrewEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]CrewEvent, len(r.items))
	n := copy(out, r.items[r.next:])
	copy(out[n:], r.items[:r.next])
	return out
}

func (r *crewTrail) lifecycle(ev SessionEvent) {
	none := AgentStateNone.Name()
	if ev.Type != EventAgentState && ev.Type != EventWindowClosed {
		return
	}
	parent, host := ev.link.parent.Window, ""
	if l := ev.link.far; l != nil {
		parent, host = l.Window, l.Machine
	}
	switch {
	case ev.Type == EventAgentState && ev.hookPrevState == none && ev.State != none:
		r.push(CrewEvent{Kind: "started", From: parent, FromHost: host, To: ev.Window, Title: ev.hookTitle})
	case (ev.Type == EventWindowClosed || ev.Type == EventAgentState && ev.State == none) && ev.hookPrevState != none && ev.hookPrevState != "":
		r.push(CrewEvent{Kind: "ended", From: ev.Window, To: parent, ToHost: host, Title: ev.hookTitle})
	}
}

func (d *Daemon) crewInteraction(cs *connState, s *Session, kind, target, title string) {
	if d.agentsOff.Load() {
		return
	}
	pa := d.paneAuthority(cs)
	if !pa.inPane() || pa.hosted || pa.window == target {
		return
	}
	from := d.manager.GetSessionByID(pa.sessionID)
	if from != nil && from.hasCrewAgent(pa.window) && s.hasCrewAgent(target) {
		s.crew.add(kind, pa.window, target, title)
	}
}

func (s *Session) hasCrewAgent(id string) bool {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	i, err := findWindowIndex(s.state.Windows, id, false)
	return err == nil && isAgentWindow(s.state.Windows[i])
}

func (b *agentBus) crewMail(sid, inbox string, events []CrewEvent) []CrewEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	box := b.boxes[sid]
	if box == nil {
		return events
	}
	for _, m := range box.msgs {
		if inbox != "" && m.To != inbox {
			continue
		}
		e := CrewEvent{At: m.SentAt, Kind: "mail", From: m.From, To: m.To, FromHost: cmp.Or(m.OriginLink, m.OriginHost)}
		if m.Origin == AgentOriginLink && e.From == "" {
			e.From = m.FromLabel
		}
		title := cmp.Or(m.Subject, m.Text)
		if m.Kind == agentMsgAsk {
			if inbox != "" || m.SettledBy == askSettledStalled || m.SettledBy == askSettledCallerGone || m.SettledBy == "timeout" {
				continue
			}
			e.Kind, e.From, e.To, title = "answer", e.To, e.From, m.Text
			e.FromHost, e.ToHost = "", e.FromHost
		}
		e.Title = attentionText(title, 96)
		events = append(events, e)
	}
	return events
}

func crewTasks(tasks []TaskState, events []CrewEvent, titles map[string]string) []CrewEvent {
	var cutoff int64
	for _, t := range tasks {
		if t.Holder != "" {
			titles[t.Holder] = t.Title
		}
		from := t.By
		for _, ev := range t.History {
			if ev.Action != TaskActionClaimed || ev.Holder == "" {
				continue
			}
			if ev.At < cutoff {
				from = ev.Holder
				continue
			}
			if len(events) >= 2*crewLimit {
				sortCrewEvents(events)
				copy(events, events[len(events)-crewLimit:])
				events = events[:crewLimit]
				cutoff = events[0].At
			}
			e := CrewEvent{At: ev.At, Kind: "task", TaskID: t.ID, From: from, To: ev.Holder, Title: attentionText(t.Title, 96)}
			if host, id, ok := splitRemoteHolder(from); ok {
				e.FromHost, e.From = host, id
			}
			if host, id, ok := splitRemoteHolder(ev.Holder); ok {
				e.ToHost, e.To = host, id
			}
			events = append(events, e)
			from = ev.Holder
		}
	}
	return events
}

type crewParams struct {
	Watch       bool   `json:"watch"`
	Session     string `json:"session"`
	AllSessions bool   `json:"all_sessions"`
}

func (d *Daemon) verbCrewMap(cs *connState, params json.RawMessage) (any, *verbError) {
	var p crewParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.AllSessions && p.Session != "" {
		return nil, invalidParam("session", "all_sessions includes every session. Omit session")
	}
	var single *Session
	if !p.AllSessions {
		s, verr := d.resolveVerbSession(cs, p.Session)
		if verr != nil {
			return nil, verr
		}
		single = s
	}
	out := d.crewSnapshot(cs, single)
	if p.Watch {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		if cs.streaming {
			return nil, verbErrVerb(ErrVerbInvalidRequest, "This connection already has a subscription.", "unsubscribe", "Stop the subscription first.")
		}
		sub := &eventSub{stop: make(chan struct{}), crew: &crewWatch{single: single, last: out}}
		cs.eventSub, cs.pendingStream, cs.streaming = sub, sub, true
	}
	return out, nil
}

func (d *Daemon) crewSnapshot(cs *connState, single *Session) CrewMap {
	sessions := []*Session{single}
	if single == nil {
		sessions = d.agentSessions()
	}
	out := CrewMap{Type: "crew_map", Host: federation.LocalHostName, Untrusted: true, Agents: []CrewAgent{}, Events: []CrewEvent{}}
	pa := d.paneAuthority(cs)
	person := pa == nil && d.mayActAsHuman(cs) && (cs == nil || cs.scope.Load() == nil)
	mail := person && (cs == nil || !cs.viaLink || d.linkPolicy(cs).Allows(config.LinkAllowMail))
	titles := map[string]string{}
	now := d.evidenceNow().UnixNano()
	for _, s := range sessions {
		name := s.Name()
		limited := pa != nil && pa.plugin == "" && !pa.grants.Has(GrantAdmin) && !d.paneReads(pa, name)
		windows, _, _, tasks := s.agentListSnapshot(false)
		var events []CrewEvent
		briefs := make(map[string]string)
		switch {
		case person:
			events = s.crew.snapshot()
			if !mail {
				events = slices.DeleteFunc(events, func(e CrewEvent) bool {
					return e.Kind == "mail" || e.Kind == "question" || e.Kind == "answer"
				})
			}
			for i := range events {
				e := &events[i]
				if e.Kind == "prompt" && e.Title != "" {
					briefs[e.To] = e.Title
				}
				if e.Kind == "ended" {
					delete(briefs, e.From)
				}
			}
			events = crewTasks(tasks, events, titles)
			if mail {
				events = d.agents.crewMail(s.ID, "", events)
			}
		case !limited && pa != nil && pa.inPane() && pa.sessionID == s.ID && pa.via != viaToken && cs.scope.Load() == nil:
			events = d.agents.crewMail(s.ID, pa.window, nil)
		}
		sortCrewEvents(events)
		events = events[max(0, len(events)-crewLimit):]
		if len(events) == crewLimit {
			if out.eventFloor == nil {
				out.eventFloor = make(map[string]int64)
			}
			out.eventFloor[s.ID] = events[0].At
		}
		for i := range events {
			events[i].Session = name
			events[i].sessionID = s.ID
		}
		out.Events = append(out.Events, events...)
		for i := range windows {
			w := &windows[i]
			claim := s.agentClaimFor(w.ID)
			state, reason, ended := agentListState(s, w, claim)
			if !ended && !isAgentWindow(*w) {
				continue
			}
			a := CrewAgent{Window: w.ID, Session: name, Name: windowLabelOf(w), State: state, Limited: limited,
				Harness: firstNonEmpty(w.AgentHarness, claim.harness, w.AgentSessionHarness)}
			if !limited {
				meta := agentMetaMap(w.AgentMeta, now)
				a.Since, a.Reason, a.Message = w.AgentStateAt, cmp.Or(reason, agentBlockedBy(*w)), w.AgentMessage
				a.Model, a.Plan, a.Cost = meta[integration.MetaModel], meta[integration.MetaPlan], meta[integration.MetaCost]
				a.Context = agentContextOf(meta)
				a.Parent = w.StartedBy
				if w.AgentLink != nil && w.StartedBy != nil {
					a.Root = &w.AgentLink.Root
				}
				if l := w.LinkLead; l != nil {
					a.LinkLead = &LinkLead{Machine: l.Machine, Window: l.Window, Pinned: l.Pinned}
				}
				if person {
					a.Work = attentionText(cmp.Or(meta[AgentMetaPrompt], briefs[w.ID]), 96)
				}
			}
			out.Agents = append(out.Agents, a)
		}
	}
	for i := range out.Agents {
		a := &out.Agents[i]
		if title := titles[a.Window]; title != "" {
			a.Work = attentionText(title, 96)
		}
	}
	sortCrewEvents(out.Events)
	if person {
		out.Samples = d.crewSamples(out.Agents)
	}
	return out
}

func sortCrewEvents(events []CrewEvent) {
	sort.SliceStable(events, func(i, j int) bool { return events[i].At < events[j].At })
}
