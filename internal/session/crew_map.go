package session

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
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
	Started  int64         `json:"started_at,omitempty"`
	States   []CrewMark    `json:"states,omitempty"`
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
	FromPane bool   `json:"from_pane,omitempty"`
	ToHost   string `json:"to_host,omitempty"`

	sessionID string
}

// CrewMark is one change of an agent's state. At is in Unix nanoseconds, and
// the state holds until the next mark. The daemon keeps the newest marks only.
type CrewMark struct {
	At    int64  `json:"at"`
	State string `json:"state"`
}

const (
	crewLimit = 128
	crewMarks = 48
)

type crewTrail struct {
	mu    sync.Mutex
	items []CrewEvent
	next  int
	began map[string]int64
	marks map[string][]CrewMark
}

func (r *crewTrail) add(kind, from, to, title string) {
	r.push(CrewEvent{Kind: kind, From: from, To: to, Title: title})
}

func (r *crewTrail) push(e CrewEvent) {
	if e.At == 0 {
		e.At = time.Now().UnixNano()
	}
	if e.Kind == "prompt" {
		e.Title = CrewTaskTitle(e.Title)
	}
	e.Title = attentionText(e.Title, 96)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.note(e)
	if len(r.items) < crewLimit {
		r.items = append(r.items, e)
		return
	}
	r.items[r.next] = e
	r.next = (r.next + 1) % crewLimit
}

func (r *crewTrail) note(e CrewEvent) {
	switch e.Kind {
	case "started":
		if r.began == nil {
			r.began = map[string]int64{}
		}
		r.began[e.To] = e.At
	case "ended":
		delete(r.began, e.From)
		delete(r.marks, e.From)
	}
}

func (r *crewTrail) mark(window, state string, at int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.marks[window]
	if n := len(list); n > 0 && list[n-1].State == state {
		return
	}
	if r.marks == nil {
		r.marks = map[string][]CrewMark{}
	}
	if len(list) >= crewMarks {
		list = append(list[:0:0], list[len(list)-crewMarks+1:]...)
	}
	r.marks[window] = append(list, CrewMark{At: at, State: state})
}

func (r *crewTrail) states() map[string][]CrewMark {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string][]CrewMark, len(r.marks))
	for id, list := range r.marks {
		out[id] = slices.Clone(list)
	}
	return out
}

func (r *crewTrail) adopt(items []CrewEvent, began map[string]int64, marks map[string][]CrewMark) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items, r.next = items[max(0, len(items)-crewLimit):], 0
	r.began, r.marks = maps.Clone(began), maps.Clone(marks)
	if len(began) == 0 {
		for _, e := range items {
			r.note(e)
		}
	}
}

func (r *crewTrail) snapshot() []CrewEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]CrewEvent, len(r.items))
	n := copy(out, r.items[r.next:])
	copy(out[n:], r.items[:r.next])
	return out
}

func (r *crewTrail) starts() map[string]int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return maps.Clone(r.began)
}

func (r *crewTrail) takePane(id string) (int64, []CrewMark) {
	r.mu.Lock()
	defer r.mu.Unlock()
	began, marks := r.began[id], r.marks[id]
	delete(r.began, id)
	delete(r.marks, id)
	return began, marks
}

func (r *crewTrail) putPane(id string, began int64, marks []CrewMark) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.began, id)
	delete(r.marks, id)
	if began != 0 {
		if r.began == nil {
			r.began = make(map[string]int64)
		}
		r.began[id] = began
	}
	if len(marks) > 0 {
		if r.marks == nil {
			r.marks = make(map[string][]CrewMark)
		}
		r.marks[id] = marks
	}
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
	if ev.Type == EventAgentState && ev.State != none {
		r.mark(ev.Window, ev.State, time.Now().UnixNano())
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
		if m.Origin == AgentOriginLink {
			e.FromHost = cmp.Or(e.FromHost, "Another machine")
			switch {
			case m.Kind == agentMsgAsk:
				e.From = cmp.Or(m.From, e.FromHost)
			case m.OriginPane != "" && (m.OriginLink != "" || m.LeadLink == LeadLinkPinned):
				e.From, e.FromPane = m.OriginPane, true
			default:
				e.From = ""
			}
		} else if m.ClaimedHuman {
			e.From = "Unverified sender"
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
	refs := make(map[string]*PaneRef)
	liveRef := func(ref *PaneRef) *PaneRef {
		if ref == nil {
			return nil
		}
		if known := refs[ref.Window]; known != nil {
			return known
		}
		if name := d.sessionOfWindow(ref.Window); name != "" {
			live := &PaneRef{Session: name, Window: ref.Window}
			refs[ref.Window] = live
			return live
		}
		return ref
	}
	titles := map[string]string{}
	now := d.evidenceNow().UnixNano()
	for _, s := range sessions {
		name := s.Name()
		limited := pa != nil && pa.plugin == "" && !pa.grants.Has(GrantAdmin) && !d.paneReads(pa, name)
		windows, _, _, tasks := s.agentListSnapshot(false)
		began, marks := s.crew.starts(), s.crew.states()
		var events []CrewEvent
		briefs := make(map[string]string)
		switch {
		case person:
			events = s.crew.snapshot()
			if !mail {
				events = sortx.DeleteFunc(events, func(e CrewEvent) bool {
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
				a.Started, a.States = began[w.ID], marks[w.ID]
				a.Since, a.Reason, a.Message = w.AgentStateAt, cmp.Or(reason, agentBlockedBy(*w)), w.AgentMessage
				a.Model, a.Plan, a.Cost = meta[integration.MetaModel], meta[integration.MetaPlan], meta[integration.MetaCost]
				a.Context = agentContextOf(meta)
				a.Parent = liveRef(w.StartedBy)
				if w.AgentLink != nil && w.StartedBy != nil {
					a.Root = liveRef(&w.AgentLink.Root)
				}
				if l := w.LinkLead; l != nil {
					a.LinkLead = &LinkLead{Machine: l.Machine, Window: l.Window, Pinned: l.Pinned}
				}
				if person {
					a.Work = attentionText(CrewTaskTitle(cmp.Or(meta[AgentMetaPrompt], briefs[w.ID])), 96)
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
