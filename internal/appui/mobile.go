package appui

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// MobileModel keeps the lists an app shows up to date from one daemon. Watch
// keeps it live: an Inbox event changes the items in place, and an event
// that changes the agents, sessions or machines reads those lists again.
type MobileModel struct {
	*Model
	reading         sync.Mutex
	narrow          bool
	onlyTerminals   bool
	machineDisabled bool
	again           context.CancelFunc
	asking          bool
	news            []itemNews
}

type itemNews struct {
	action string
	item   dc.AttentionItem
}

// Lists names lists of the model, to read again.
type Lists uint8

// The lists of the model.
const (
	ListAgents Lists = 1 << iota
	ListItems
	ListSessions
	ListHosts

	AllLists = ListAgents | ListItems | ListSessions | ListHosts
)

// NewMobileModel is a model of the daemon behind r. changed runs after each
// change, on any goroutine.
func NewMobileModel(r *dc.Remote, changed func()) *MobileModel {
	return &MobileModel{Model: NewModel(r, changed)}
}

// AgentsDisabled reports whether the app or this machine has disabled agent features.
func (m *MobileModel) AgentsDisabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st.AgentsDisabled
}

// SetOnlyTerminals stops agent reads and replaces the active event subscription.
func (m *MobileModel) SetOnlyTerminals(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.onlyTerminals == on {
		return
	}
	m.onlyTerminals = on
	m.setAgentsDisabled(on || m.machineDisabled)
}

func (m *MobileModel) setAgentsDisabled(off bool) {
	if m.st.AgentsDisabled == off {
		return
	}
	m.st.AgentsDisabled = off
	m.st.Agents, m.st.Items, m.st.Grown = nil, nil, nil
	m.st.Tasked = 0
	if m.again != nil {
		m.again()
	}
}

// Refresh reads every list again, for a person who asks. On a machine that has
// disabled agent features it first checks if they are on again.
func (m *MobileModel) Refresh() error {
	m.mu.Lock()
	check := m.machineDisabled && !m.onlyTerminals
	m.mu.Unlock()
	if check {
		m.checkAgents()
	}
	return m.Read(AllLists)
}

func (m *MobileModel) checkAgents() {
	if _, err := m.r.Agents(); err != nil {
		return
	}
	if _, err := m.attention(); err != nil {
		return
	}
	m.mu.Lock()
	m.machineDisabled = false
	m.setAgentsDisabled(m.onlyTerminals)
	m.mu.Unlock()
}

// Read reads some of the lists again.
func (m *MobileModel) Read(what Lists) error {
	m.reading.Lock()
	defer m.reading.Unlock()
	m.mu.Lock()
	next := m.st
	if next.AgentsDisabled {
		what &= ListSessions | ListHosts
	}
	m.mu.Unlock()
	if what == 0 {
		return nil
	}
	var err error
	if what&ListAgents != 0 {
		next.Agents, err = m.r.Agents()
	}
	if err == nil && what&ListItems != 0 {
		m.mu.Lock()
		read := !m.st.AgentsDisabled
		m.asking = read
		m.mu.Unlock()
		if read {
			next.Items, err = m.attention()
		}
	}
	if dc.VerbErrCode(err) == "agents_disabled" {
		m.mu.Lock()
		m.machineDisabled = true
		m.setAgentsDisabled(true)
		m.mu.Unlock()
		what &= ListSessions | ListHosts
		err = nil
	}
	if err == nil && what&ListSessions != 0 {
		next.Sessions, err = m.r.Sessions()
		next.Daemon = m.r.Instance()
	}
	if err == nil && what&ListHosts != 0 {
		next.Hosts, next.Local, err = m.r.Hosts()
	}
	m.mu.Lock()
	if m.st.AgentsDisabled {
		what &= ListSessions | ListHosts
	}
	if err != nil {
		m.st.Err = err.Error()
	} else {
		if what&ListAgents != 0 {
			keepWorks(next.Agents, m.st.Agents, time.Now())
			m.st.Agents, m.st.Refreshed = next.Agents, time.Now()
		}
		if what&ListItems != 0 {
			m.st.Items = next.Items
			for _, n := range m.news {
				m.st.Items = applyAttention(m.st.Items, n.action, n.item)
			}
		}
		if what&ListSessions != 0 {
			m.st.Sessions, m.st.Daemon = next.Sessions, next.Daemon
		}
		if what&ListHosts != 0 {
			m.st.Hosts, m.st.Local = next.Hosts, next.Local
		}
		if what == AllLists || m.st.AgentsDisabled && what == ListSessions|ListHosts {
			m.st.Refreshed = time.Now()
			m.st.Read = next.Opened
		}
		m.st.Err = ""
	}
	m.asking, m.news = false, nil
	m.mu.Unlock()
	m.changed()
	return err
}

// MobileWatchTypes are the events the model reads.
var MobileWatchTypes = []string{
	dc.EventAttention, dc.EventAgentState, dc.EventSessionCreated, dc.EventSessionClosed,
	dc.EventSessionLabelled, dc.EventWindowCreated, dc.EventWindowClosed, dc.EventWindowRetitled,
	dc.EventWindowMoved, dc.EventWindowMinimized, dc.EventWindowRestored, dc.EventLayoutChanged,
	dc.EventWorkspaceRenamed, dc.EventWindowExit, dc.EventHostChanged, dc.EventTranscript,
	dc.EventTaskClaimed, dc.EventTaskFinished, dc.EventTaskChanged,
}

var terminalWatchTypes = []string{
	dc.EventSessionCreated, dc.EventSessionClosed, dc.EventSessionLabelled, dc.EventWindowCreated, dc.EventWindowClosed, dc.EventWindowRetitled,
	dc.EventWindowMoved, dc.EventWindowMinimized, dc.EventWindowRestored, dc.EventLayoutChanged, dc.EventWorkspaceRenamed, dc.EventWindowExit, dc.EventHostChanged,
}

// MetaNow is the key in the meta of an agent for the tool that it runs now, as
// TOOL: TARGET.
const MetaNow = "now"

// NarrowTypes are the events a narrow model reads: what agents do and ask.
var NarrowTypes = []string{dc.EventAttention, dc.EventAgentState, dc.EventAgentActivity, dc.EventWindowClosed, dc.EventWindowExit}

// Narrow makes the model read only NarrowTypes, for an app that nobody looks
// at. Off, the model reads every event and list again.
func (m *MobileModel) Narrow(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.narrow != on && !m.st.AgentsDisabled && m.again != nil {
		m.again()
	}
	m.narrow = on
}

func (m *MobileModel) watchTypes(ctx context.Context) (context.Context, []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.again != nil {
		m.again()
	}
	ctx, m.again = context.WithCancel(ctx)
	if m.st.AgentsDisabled {
		return ctx, terminalWatchTypes
	}
	if m.narrow {
		return ctx, NarrowTypes
	}
	return ctx, MobileWatchTypes
}

// Watch keeps the model live until ctx ends. It reads every list again
// each time the stream opens, since events from before it are lost.
func (m *MobileModel) Watch(ctx context.Context) {
	var mu sync.Mutex
	var due Lists
	wake := make(chan struct{}, 1)
	read := make(chan struct{})
	go func() {
		defer close(read)
		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
			}
			mu.Lock()
			what := due
			due = 0
			mu.Unlock()
			_ = m.Read(what)
		}
	}()
	for ctx.Err() == nil {
		wctx, types := m.watchTypes(ctx)
		m.r.Watch(wctx, types, func(ev dc.Event) {
			if wctx.Err() != nil {
				return
			}
			what := m.Apply(ev)
			if what == 0 {
				return
			}
			mu.Lock()
			due |= what
			mu.Unlock()
			select {
			case wake <- struct{}{}:
			default:
			}
		})
	}
	<-read
}

// Apply takes one event. What the event says is in the State at once, and
// Apply returns the lists that must be read again for the rest.
func (m *MobileModel) Apply(ev dc.Event) Lists {
	m.mu.Lock()
	off := m.st.AgentsDisabled
	m.mu.Unlock()
	if off && ev.Type != dc.WatchUp && ev.Type != dc.WatchDown && !slices.Contains(terminalWatchTypes, ev.Type) {
		return 0
	}
	switch ev.Type {
	case dc.WatchUp:
		m.mu.Lock()
		m.titles.Reset()
		m.st.Opened = marks.Add(1)
		m.mu.Unlock()
		m.setUp(true)
		return AllLists
	case dc.EventTranscript:
		m.mu.Lock()
		if m.st.AgentsDisabled {
			m.mu.Unlock()
			return 0
		}
		grown := maps.Clone(m.st.Grown)
		if grown == nil {
			grown = map[string]uint64{}
		}
		grown[ev.Window] = marks.Add(1)
		m.st.Grown = grown
		m.mu.Unlock()
		m.changed()
		return 0
	case dc.WatchDown:
		m.setUp(false)
		return 0
	case dc.EventAgentState:
		m.mu.Lock()
		m.st.Agents = slices.Clone(m.st.Agents)
		if i := m.agentLocked(ev); i >= 0 && (m.st.Agents[i].State != ev.State || m.st.Agents[i].QuietSince != 0) {
			was := m.st.Agents[i]
			ag := &m.st.Agents[i]
			ag.State, ag.Reason, ag.LastHeard = ev.State, ev.Reason, 0
			if was.State != ev.State {
				ag.StateAt = time.Now().UnixNano()
			}
			keepWork(ag, &was, time.Now())
		}
		m.mu.Unlock()
		m.changed()
		return ListAgents
	case dc.EventAgentActivity:
		m.stepped(ev)
		return 0
	case dc.EventWindowClosed:
		m.retitled(ev)
		m.mu.Lock()
		if i := m.agentLocked(ev); i >= 0 {
			m.st.Agents = slices.Delete(slices.Clone(m.st.Agents), i, i+1)
		}
		m.endedLocked(ev.Window)
		m.st.Gone = withPane(m.st.Gone, ev.Window)
		m.mu.Unlock()
		m.panesMoved(ev.Session)
		return ListAgents
	case dc.EventWindowExit:
		m.mu.Lock()
		m.endedLocked(ev.Window)
		m.mu.Unlock()
		m.panesMoved(ev.Session)
		return 0
	case dc.EventWindowRetitled:
		if !m.retitled(ev) {
			return 0
		}
		m.panesMoved(ev.Session)
		return ListAgents
	case dc.EventWindowCreated, dc.EventWindowMoved:
		m.panesMoved(ev.Session)
		return ListAgents
	case dc.EventWindowMinimized, dc.EventWindowRestored, dc.EventLayoutChanged, dc.EventWorkspaceRenamed:
		m.panesMoved(ev.Session)
		return 0
	case dc.EventSessionCreated, dc.EventSessionClosed:
		m.panesMoved(ev.Session)
		return ListSessions | ListAgents
	case dc.EventSessionLabelled:
		return ListSessions
	case dc.EventTaskClaimed, dc.EventTaskFinished, dc.EventTaskChanged:
		m.mu.Lock()
		if m.st.AgentsDisabled {
			m.mu.Unlock()
			return 0
		}
		m.st.Tasked = marks.Add(1)
		m.mu.Unlock()
		m.changed()
		return 0
	case dc.EventHostChanged:
		if !m.State().Fresh() {
			return AllLists
		}
		return ListHosts
	case dc.EventAttention:
		if ev.Attention == nil {
			return ListItems
		}
		m.mu.Lock()
		if m.st.AgentsDisabled {
			m.mu.Unlock()
			return 0
		}
		if ev.Attention.Closed == dc.AttentionClosedAgentsDisabled && ev.Attention.Host == "" {
			m.machineDisabled = true
			m.setAgentsDisabled(true)
			m.mu.Unlock()
			m.changed()
			return 0
		}
		m.st.Items = applyAttention(m.st.Items, ev.Action, *ev.Attention)
		if m.asking {
			m.news = append(m.news, itemNews{ev.Action, *ev.Attention})
		}
		m.mu.Unlock()
		m.changed()
	}
	return 0
}

func (m *MobileModel) stepped(ev dc.Event) {
	var got struct {
		Entry struct {
			Kind   string `json:"kind"`
			Tool   string `json:"tool"`
			Target string `json:"target"`
		} `json:"entry"`
	}
	if jsonx.Unmarshal(ev.Raw, &got) != nil {
		return
	}
	now := got.Entry.Tool
	switch got.Entry.Kind {
	case "tool":
		if got.Entry.Target != "" {
			now += ": " + got.Entry.Target
		}
	case "prompt", "tool_failed", "turn_end":
		now = ""
	default:
		return
	}
	m.mu.Lock()
	i := m.agentLocked(ev)
	if i < 0 {
		m.mu.Unlock()
		return
	}
	m.st.Agents = slices.Clone(m.st.Agents)
	meta := maps.Clone(m.st.Agents[i].Meta)
	if meta == nil {
		meta = map[string]any{}
	}
	delete(meta, MetaNow)
	if now != "" {
		meta[MetaNow] = now
	}
	m.st.Agents[i].Meta = meta
	m.mu.Unlock()
	m.changed()
}

func (m *MobileModel) agentLocked(ev dc.Event) int {
	return slices.IndexFunc(m.st.Agents, func(ag dc.Agent) bool {
		return ag.Host == "" && ag.Window == ev.Window && ag.Session == ev.Session
	})
}

func (m *MobileModel) endedLocked(window string) {
	m.st.Ended = withPane(m.st.Ended, window)
}

func withPane(panes map[string]bool, window string) map[string]bool {
	panes = maps.Clone(panes)
	if panes == nil {
		panes = map[string]bool{}
	}
	panes[window] = true
	return panes
}

func (m *MobileModel) panesMoved(session string) {
	m.mu.Lock()
	moved := maps.Clone(m.st.Moved)
	if moved == nil {
		moved = map[string]uint64{}
	}
	moved[session] = marks.Add(1)
	m.st.Moved = moved
	m.mu.Unlock()
	m.changed()
}
