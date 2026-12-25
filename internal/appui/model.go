package appui

import (
	"context"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// State is what the model knows, as one value a view reads.
type State struct {
	Agents   []dc.Agent
	Items    []dc.AttentionItem
	Sessions []dc.SessionRow
	Hosts    []dc.HostReport
	// Local is this machine's own load.
	Local dc.HostReport
	Inbox Inbox
	// Up is set while the event stream is open.
	Up bool
	// Read is the Opened that the lists were last read after. See Fresh.
	Read uint64
	// Daemon names the run of the daemon that gave Sessions, or is empty when
	// it is not known.
	Daemon string
	// Refreshed is the time of the last successful list refresh.
	Refreshed time.Time
	// Err is the last error of a refresh, empty after one that worked.
	Err string
	// Opened marks when the event stream opened last, and Grown when the
	// conversation of a pane, by its window id, grew last. See Mark.
	Opened uint64
	Grown  map[string]uint64
	// Moved marks when the panes of a session, by its name, changed last: a
	// pane opened, closed or moved, or their layout or a name did. See
	// PanesMark.
	Moved map[string]uint64
	// Tasked marks when a task card changed last. See TasksMark.
	Tasked uint64
	// Ended holds the panes, by window id, that closed or whose program
	// ended while the event stream was open.
	Ended map[string]bool
	// Gone holds the panes of Ended that closed.
	Gone map[string]bool
}

// PanesMark names what a client knows of the panes of a session. A client
// that read them at one mark reads them again when the mark is another.
func (s State) PanesMark(session string) uint64 {
	return max(s.Opened, s.Moved[session])
}

// TasksMark names what a client knows of the task cards of the machine. A
// client that read them at one mark reads them again when the mark is another.
func (s State) TasksMark() uint64 { return max(s.Opened, s.Tasked) }

// Mark names what a client knows of the conversation in a pane: it changes
// when the conversation grows, and each time the event stream opens, since
// what grew before is not told again. A client that read at one mark reads
// again when the mark is another. It is 0 before the stream opens first.
func (s State) Mark(window string) uint64 {
	return max(s.Opened, s.Grown[window])
}

var marks atomic.Uint64

// Model keeps the lists an app shows up to date from one daemon. Watch
// keeps it live: an Inbox event changes the items in place, and an event
// that changes the agents, sessions or machines reads those lists again.
type Model struct {
	r       *dc.Remote
	changed func()
	reading sync.Mutex

	mu     sync.Mutex
	st     State
	narrow bool
	again  context.CancelFunc
	// asking is set while a list of the items is on its way, and news are the
	// changes of items that came since it was asked for.
	asking bool
	news   []itemNews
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

// NewModel is a model of the daemon behind r. changed runs after each
// change, on any goroutine.
func NewModel(r *dc.Remote, changed func()) *Model {
	if changed == nil {
		changed = func() {}
	}
	return &Model{r: r, changed: changed}
}

// Fresh reports whether the lists are from after the event stream opened, so
// that an item that is not in them is closed.
func (s State) Fresh() bool { return s.Up && s.Read == s.Opened }

// State is a copy of what the model knows now.
func (m *Model) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.st
	st.Agents = slices.Clone(st.Agents)
	st.Items = slices.Clone(st.Items)
	st.Inbox = BuildInbox(st.Agents, st.Items)
	return st
}

// Refresh reads every list again.
func (m *Model) Refresh() error { return m.Read(AllLists) }

// Read reads some of the lists again.
func (m *Model) Read(what Lists) error {
	m.reading.Lock()
	defer m.reading.Unlock()
	m.mu.Lock()
	next := m.st
	m.mu.Unlock()
	var err error
	if what&ListAgents != 0 {
		next.Agents, err = m.r.Agents()
	}
	if err == nil && what&ListItems != 0 {
		m.mu.Lock()
		m.asking = true
		m.mu.Unlock()
		next.Items, err = m.attention()
	}
	if err == nil && what&ListSessions != 0 {
		next.Sessions, err = m.r.Sessions()
		next.Daemon = m.r.Instance()
	}
	if err == nil && what&ListHosts != 0 {
		next.Hosts, next.Local, err = m.r.Hosts()
	}
	m.mu.Lock()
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
		if what == AllLists {
			m.st.Read = next.Opened
		}
		m.st.Err = ""
	}
	m.asking, m.news = false, nil
	m.mu.Unlock()
	m.changed()
	return err
}

// WatchTypes are the events the model reads.
var WatchTypes = []string{
	dc.EventAttention, dc.EventAgentState, dc.EventSessionCreated, dc.EventSessionClosed,
	dc.EventSessionLabelled, dc.EventWindowCreated, dc.EventWindowClosed, dc.EventWindowRetitled,
	dc.EventWindowMoved, dc.EventWindowMinimized, dc.EventWindowRestored, dc.EventLayoutChanged,
	dc.EventWorkspaceRenamed, dc.EventWindowExit, dc.EventHostChanged, dc.EventTranscript,
	dc.EventTaskClaimed, dc.EventTaskFinished, dc.EventTaskChanged,
}

// MetaNow is the key in the meta of an agent for the tool that it runs now, as
// TOOL: TARGET.
const MetaNow = "now"

// NarrowTypes are the events a narrow model reads: what agents do and ask.
var NarrowTypes = []string{dc.EventAttention, dc.EventAgentState, dc.EventAgentActivity, dc.EventWindowClosed, dc.EventWindowExit}

// Narrow makes the model read only NarrowTypes, for an app that nobody looks
// at. Off, the model reads every event and list again.
func (m *Model) Narrow(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.narrow != on && m.again != nil {
		m.again()
	}
	m.narrow = on
}

func (m *Model) watchTypes(ctx context.Context) (context.Context, []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.again != nil {
		m.again()
	}
	ctx, m.again = context.WithCancel(ctx)
	if m.narrow {
		return ctx, NarrowTypes
	}
	return ctx, WatchTypes
}

// Watch keeps the model live until ctx ends. It reads every list again
// each time the stream opens, since events from before it are lost.
func (m *Model) Watch(ctx context.Context) {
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
func (m *Model) Apply(ev dc.Event) Lists {
	switch ev.Type {
	case dc.WatchUp:
		m.mu.Lock()
		m.st.Opened = marks.Add(1)
		m.mu.Unlock()
		m.setUp(true)
		return AllLists
	case dc.EventTranscript:
		m.mu.Lock()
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
	case dc.EventWindowCreated, dc.EventWindowRetitled, dc.EventWindowMoved:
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
		m.st.Tasked = marks.Add(1)
		m.mu.Unlock()
		m.changed()
		return 0
	case dc.EventHostChanged:
		return AllLists
	case dc.EventAttention:
		if ev.Attention == nil {
			return ListItems
		}
		m.mu.Lock()
		m.st.Items = applyAttention(m.st.Items, ev.Action, *ev.Attention)
		if m.asking {
			m.news = append(m.news, itemNews{ev.Action, *ev.Attention})
		}
		m.mu.Unlock()
		m.changed()
	}
	return 0
}

func (m *Model) stepped(ev dc.Event) {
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

func (m *Model) agentLocked(ev dc.Event) int {
	return slices.IndexFunc(m.st.Agents, func(ag dc.Agent) bool {
		return ag.Host == "" && ag.Window == ev.Window && ag.Session == ev.Session
	})
}

func (m *Model) endedLocked(window string) {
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

func (m *Model) panesMoved(session string) {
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

func (m *Model) setUp(up bool) {
	m.mu.Lock()
	m.st.Up = up
	m.mu.Unlock()
	m.changed()
}

func applyAttention(items []dc.AttentionItem, action string, it dc.AttentionItem) []dc.AttentionItem {
	i := slices.IndexFunc(items, func(x dc.AttentionItem) bool { return x.ID == it.ID })
	switch {
	case action == dc.AttentionClosed && it.Closed == dc.AttentionClosedSnoozed:
		it.Closed = ""
		if it.SnoozedUntil == 0 {
			it.SnoozedUntil = -1
		}
		items = slices.Clone(items)
		if i >= 0 {
			items[i] = it
		} else {
			items = append(items, it)
		}
	case action == dc.AttentionClosed:
		if i >= 0 {
			items = slices.Delete(slices.Clone(items), i, i+1)
		}
	case i >= 0:
		items = slices.Clone(items)
		items[i] = it
	default:
		items = append(slices.Clone(items), it)
	}
	return items
}

func (m *Model) attention() ([]dc.AttentionItem, error) {
	var out struct {
		Items []dc.AttentionItem `json:"items"`
	}
	err := m.r.Call("list-attention", map[string]any{"include_snoozed": true}, &out)
	return out.Items, err
}

// Mark runs mark-attention as the person, with params such as
// {"id": ID, "action": "snooze", "for_ms": N}: snooze, wake, restore, settle
// or unsettle. It returns the id the computer gives back: with settle, the
// finished turn it closed, which unsettle takes to put it back.
func (m *Model) Mark(params map[string]any) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := m.r.CallHuman("mark-attention", params, &out)
	return out.ID, err
}

// Dismiss closes an Inbox item for the person.
func (m *Model) Dismiss(id string) error {
	return m.r.CallHuman("dismiss-attention", map[string]any{"id": id}, nil)
}

// Approve allows a held approval once, or always when always is set.
func (m *Model) Approve(it dc.AttentionItem, always bool) error {
	d := dc.DecideOnce
	if always {
		d = dc.DecideAlways
	}
	return m.r.ReplyApproval(it, d, "")
}

// Deny refuses a held approval, with an optional message for the agent.
func (m *Model) Deny(it dc.AttentionItem, message string) error {
	return m.r.ReplyApproval(it, dc.DecideDeny, message)
}

// Thread reads the messages of a session, the oldest first. A thread of
// zero reads every thread.
func (m *Model) Thread(session string, thread uint64) ([]dc.Message, error) {
	msgs, err := m.r.Messages(session, thread, 200)
	slices.SortStableFunc(msgs, func(a, b dc.Message) int {
		switch {
		case a.SentAt < b.SentAt:
			return -1
		case a.SentAt > b.SentAt:
			return 1
		}
		return 0
	})
	return msgs, err
}

// Panes lists the windows of a session, as the pane list shows them.
func (m *Model) Panes(session string) ([]dc.WindowRow, error) {
	return m.r.Windows(session)
}
