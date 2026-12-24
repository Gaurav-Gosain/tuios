package appui

import (
	"context"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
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
	// Refreshed is the time of the last successful list refresh.
	Refreshed time.Time
	// Err is the last error of a refresh, empty after one that worked.
	Err string
	// Opened marks when the event stream opened last, and Grown when the
	// conversation of a pane, by its window id, grew last. See Mark.
	Opened uint64
	Grown  map[string]uint64
}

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

	mu sync.Mutex
	st State
}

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
func (m *Model) Refresh() error {
	m.mu.Lock()
	opened := m.st.Opened
	m.mu.Unlock()
	agents, err := m.r.Agents()
	var items []dc.AttentionItem
	if err == nil {
		items, err = m.attention()
	}
	var sessions []dc.SessionRow
	if err == nil {
		sessions, err = m.r.Sessions()
	}
	var hosts []dc.HostReport
	var local dc.HostReport
	if err == nil {
		hosts, local, err = m.r.Hosts()
	}
	m.mu.Lock()
	if err != nil {
		m.st.Err = err.Error()
	} else {
		m.st.Agents, m.st.Items, m.st.Sessions, m.st.Hosts, m.st.Local, m.st.Err = agents, items, sessions, hosts, local, ""
		m.st.Read = opened
		m.st.Refreshed = time.Now()
	}
	m.mu.Unlock()
	m.changed()
	return err
}

// WatchTypes are the events the model reads.
var WatchTypes = []string{
	dc.EventAttention, dc.EventAgentState, dc.EventSessionCreated, dc.EventSessionClosed,
	dc.EventSessionLabelled, dc.EventWindowCreated, dc.EventWindowClosed, dc.EventWindowRetitled,
	dc.EventHostChanged, dc.EventTranscript,
}

// Watch keeps the model live until ctx ends. It reads every list again
// each time the stream opens, since events from before it are lost.
func (m *Model) Watch(ctx context.Context) {
	m.r.Watch(ctx, WatchTypes, func(ev dc.Event) {
		if m.Apply(ev) {
			_ = m.Refresh()
		}
	})
}

// Apply takes one event. It reports whether the lists must be read again.
func (m *Model) Apply(ev dc.Event) bool {
	switch ev.Type {
	case dc.WatchUp:
		m.mu.Lock()
		m.st.Opened = marks.Add(1)
		m.mu.Unlock()
		m.setUp(true)
		return true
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
		return false
	case dc.WatchDown:
		m.setUp(false)
		return false
	case dc.EventAttention:
		if ev.Attention == nil {
			return true
		}
		m.mu.Lock()
		m.st.Items = applyAttention(m.st.Items, ev.Action, *ev.Attention)
		m.mu.Unlock()
		m.changed()
		return false
	}
	return slices.Contains(WatchTypes, ev.Type)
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
