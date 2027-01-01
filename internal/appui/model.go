package appui

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// State is what the model knows, as one value a view reads.
type State struct {
	AgentsDisabled bool
	Agents         []dc.Agent
	Items          []dc.AttentionItem
	Sessions       []dc.SessionRow
	Hosts          []dc.HostReport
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

type refreshMask uint8

const (
	refreshAgents refreshMask = 1 << iota
	refreshAttention
	refreshSessions
	refreshHosts
	refreshAll = refreshAgents | refreshAttention | refreshSessions | refreshHosts
)

const (
	defaultWatchSettle = 150 * time.Millisecond
	defaultWatchRetry  = 250 * time.Millisecond
	maxWatchRetry      = time.Minute
	refreshBitCount    = 4
)

func nextWatchRetry(d time.Duration) time.Duration {
	if d <= 0 {
		return defaultWatchRetry
	}
	if d >= maxWatchRetry/4 {
		return maxWatchRetry
	}
	return d * 4
}

type attentionEvent struct {
	action string
	item   dc.AttentionItem
}

// Model keeps the lists an app shows up to date from one daemon. Watch
// keeps it live: an Inbox event changes the items in place, and an event
// that changes the agents, sessions or machines reads those lists again.
type Model struct {
	r       *dc.Remote
	changed func()
	settle  time.Duration

	mu        sync.Mutex
	st        State
	titles    dc.Titles
	readMask  refreshMask
	attReads  int
	attDuring []attentionEvent
}

// NewModel is a model of the daemon behind r. changed runs after each
// change, on any goroutine.
func NewModel(r *dc.Remote, changed func()) *Model {
	if changed == nil {
		changed = func() {}
	}
	return &Model{r: r, changed: changed, settle: defaultWatchSettle}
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
	_, _, err := m.refresh(refreshAll)
	return err
}

func isTransportErr(err error) bool {
	if err == nil {
		return false
	}
	var verr *dc.VerbCallError
	return !errors.As(err, &verr)
}

func isPermanentVerbErr(err error) bool {
	switch dc.VerbErrCode(err) {
	case dc.ErrVerbUnknownVerb, dc.ErrVerbProtocolMismatch, dc.ErrVerbNotHuman,
		"forbidden", "invalid_params", "invalid_request":
		return true
	}
	return false
}

func (m *Model) refresh(mask refreshMask) (retryMask, refusedMask refreshMask, err error) {
	if mask == 0 {
		return 0, 0, nil
	}
	m.mu.Lock()
	opened := m.st.Opened
	attMark := 0
	if mask&refreshAttention != 0 {
		m.attReads++
		attMark = len(m.attDuring)
	}
	m.mu.Unlock()
	if mask&refreshAttention != 0 {
		defer func() {
			m.mu.Lock()
			m.attReads--
			if m.attReads == 0 {
				m.attDuring = nil
			}
			m.mu.Unlock()
		}()
	}

	var (
		agents    []dc.Agent
		items     []dc.AttentionItem
		sessions  []dc.SessionRow
		hosts     []dc.HostReport
		local     dc.HostReport
		okMask    refreshMask
		firstErr  error
		linkBroke bool
	)
	record := func(bit refreshMask, err error) {
		if err == nil {
			okMask |= bit
			return
		}
		if firstErr == nil {
			firstErr = err
		}
		if isPermanentVerbErr(err) {
			refusedMask |= bit
			return
		}
		retryMask |= bit
		if isTransportErr(err) {
			linkBroke = true
		}
	}

	if mask&refreshAgents != 0 {
		var callErr error
		agents, callErr = m.r.Agents()
		record(refreshAgents, callErr)
	}
	if mask&refreshAttention != 0 {
		if linkBroke {
			retryMask |= refreshAttention
		} else {
			var callErr error
			items, callErr = m.attention()
			record(refreshAttention, callErr)
		}
	}
	if mask&refreshSessions != 0 {
		if linkBroke {
			retryMask |= refreshSessions
		} else {
			var callErr error
			sessions, callErr = m.r.Sessions()
			record(refreshSessions, callErr)
		}
	}
	if mask&refreshHosts != 0 {
		if linkBroke {
			retryMask |= refreshHosts
		} else {
			var callErr error
			hosts, local, callErr = m.r.Hosts()
			record(refreshHosts, callErr)
		}
	}

	m.mu.Lock()
	if okMask&refreshAgents != 0 {
		m.st.Agents = agents
	}
	if okMask&refreshAttention != 0 {
		merged := items
		for _, ev := range m.attDuring[attMark:] {
			merged = applyAttention(merged, ev.action, ev.item)
		}
		m.st.Items = merged
	}
	if okMask&refreshSessions != 0 {
		m.st.Sessions = sessions
	}
	if okMask&refreshHosts != 0 {
		m.st.Hosts, m.st.Local = hosts, local
	}
	if okMask != 0 {
		if m.st.Opened == opened {
			m.readMask |= okMask
			if m.readMask == refreshAll {
				m.st.Read = opened
			}
		}
		m.st.Refreshed = time.Now()
	}
	if firstErr != nil {
		m.st.Err = firstErr.Error()
	} else if m.st.Read == m.st.Opened {
		m.st.Err = ""
	}
	m.mu.Unlock()
	m.changed()
	return retryMask, refusedMask, firstErr
}

// WatchTypes are the events the model reads.
var WatchTypes = []string{
	dc.EventAttention, dc.EventAgentState, dc.EventSessionCreated, dc.EventSessionClosed,
	dc.EventSessionLabelled, dc.EventWindowCreated, dc.EventWindowClosed, dc.EventWindowRetitled,
	dc.EventHostChanged, dc.EventTranscript,
}

// Watch keeps the model live until ctx ends. It reads every list again
// each time the stream opens, since events from before it are lost.
// Rapid refresh-triggering events are coalesced into a single scoped refresh
// so bursts do not flood the daemon or the wire. Attention events that arrive
// during an in-flight read are replayed on its result, lists that succeed are
// kept, transiently failed lists back off up to a minute, and verbs the daemon
// does not know or refuses are not retried until the stream opens again.
func (m *Model) Watch(ctx context.Context) {
	var (
		mu        sync.Mutex
		pending   refreshMask
		immediate bool
		resetFail bool
		down      bool
		wake      = make(chan struct{}, 1)
		done      = make(chan struct{})
	)
	signal := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	go func() {
		defer close(done)
		timer := time.NewTimer(time.Hour)
		timer.Stop()
		defer timer.Stop()
		armed := false

		retryTimer := time.NewTimer(time.Hour)
		retryTimer.Stop()
		defer retryTimer.Stop()
		retryArmed := false
		var (
			retryAt    [refreshBitCount]time.Time
			retryDelay [refreshBitCount]time.Duration
			refused    refreshMask
		)

		stopTimer := func(t *time.Timer, on *bool) {
			if !*on {
				return
			}
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
			*on = false
		}

		clearRetries := func() {
			stopTimer(retryTimer, &retryArmed)
			retryAt = [refreshBitCount]time.Time{}
			retryDelay = [refreshBitCount]time.Duration{}
			refused = 0
		}

		armRetry := func(now time.Time) {
			stopTimer(retryTimer, &retryArmed)
			var earliest time.Time
			for _, t := range retryAt {
				if t.IsZero() {
					continue
				}
				if earliest.IsZero() || t.Before(earliest) {
					earliest = t
				}
			}
			if earliest.IsZero() {
				return
			}
			wait := max(time.Duration(0), earliest.Sub(now))
			retryTimer.Reset(wait)
			retryArmed = true
		}

		runRefresh := func(mask refreshMask) {
			mask &^= refused
			m.mu.Lock()
			up := m.st.Up
			m.mu.Unlock()
			if !up || mask == 0 {
				return
			}
			retryMask, refusedMask, _ := m.refresh(mask)
			refused |= refusedMask

			m.mu.Lock()
			stillUp := m.st.Up
			m.mu.Unlock()
			if !stillUp {
				clearRetries()
				return
			}

			now := time.Now()
			for i := range refreshBitCount {
				bit := refreshMask(1 << i)
				if mask&bit == 0 {
					continue
				}
				if refusedMask&bit != 0 || retryMask&bit == 0 {
					retryAt[i] = time.Time{}
					retryDelay[i] = 0
					continue
				}
				if retryAt[i].IsZero() || !retryAt[i].After(now) {
					d := retryDelay[i]
					if d <= 0 {
						d = defaultWatchRetry
					}
					retryAt[i] = now.Add(d)
					retryDelay[i] = nextWatchRetry(d)
				}
			}
			armRetry(now)
		}

		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
				mu.Lock()
				isDown := down
				down = false
				rst := resetFail
				resetFail = false
				imm := immediate
				has := pending != 0
				mu.Unlock()
				if isDown {
					stopTimer(timer, &armed)
					clearRetries()
				}
				if rst {
					clearRetries()
				}
				if !has {
					continue
				}
				if imm || m.settle <= 0 {
					stopTimer(timer, &armed)
					mu.Lock()
					mask := pending
					pending = 0
					immediate = false
					mu.Unlock()
					runRefresh(mask)
					continue
				}
				if !armed {
					timer.Reset(m.settle)
					armed = true
				}
			case <-timer.C:
				armed = false
				mu.Lock()
				mask := pending
				pending = 0
				immediate = false
				mu.Unlock()
				runRefresh(mask)
			case <-retryTimer.C:
				retryArmed = false
				now := time.Now()
				var due refreshMask
				for i := range refreshBitCount {
					if !retryAt[i].IsZero() && !retryAt[i].After(now) {
						due |= refreshMask(1 << i)
					}
				}
				mu.Lock()
				mask := pending | due
				pending = 0
				immediate = false
				mu.Unlock()
				if mask != 0 {
					stopTimer(timer, &armed)
					runRefresh(mask)
				} else {
					armRetry(now)
				}
			}
		}
	}()

	m.r.Watch(ctx, WatchTypes, func(ev dc.Event) {
		mask := m.applyMask(ev)
		if ev.Type == dc.WatchDown {
			mu.Lock()
			down = true
			pending = 0
			immediate = false
			mu.Unlock()
			signal()
			return
		}
		if mask == 0 {
			return
		}
		mu.Lock()
		pending |= mask
		if ev.Type == dc.WatchUp {
			immediate = true
			resetFail = true
		}
		mu.Unlock()
		signal()
	})
	<-done
}

// Apply takes one event. It reports whether the lists must be read again.
func (m *Model) Apply(ev dc.Event) bool {
	return m.applyMask(ev) != 0
}

func (m *Model) applyMask(ev dc.Event) refreshMask {
	switch ev.Type {
	case dc.WatchUp:
		m.mu.Lock()
		m.titles.Reset()
		m.st.Opened = marks.Add(1)
		m.readMask = 0
		m.mu.Unlock()
		m.setUp(true)
		return refreshAll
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
	case dc.EventAttention:
		if ev.Attention == nil {
			return refreshAttention
		}
		m.mu.Lock()
		m.st.Items = applyAttention(m.st.Items, ev.Action, *ev.Attention)
		if m.attReads > 0 {
			m.attDuring = append(m.attDuring, attentionEvent{action: ev.Action, item: *ev.Attention})
		}
		m.mu.Unlock()
		m.changed()
		return 0
	case dc.EventHostChanged:
		return refreshHosts
	case dc.EventSessionLabelled:
		return refreshSessions
	case dc.EventWindowRetitled:
		if !m.retitled(ev) {
			return 0
		}
		return refreshAgents | refreshSessions
	case dc.EventWindowClosed:
		m.retitled(ev)
		return refreshAgents | refreshSessions
	case dc.EventAgentState, dc.EventSessionCreated, dc.EventSessionClosed,
		dc.EventWindowCreated:
		return refreshAgents | refreshSessions
	}
	if slices.Contains(WatchTypes, ev.Type) {
		return refreshAll
	}
	return 0
}

func (m *Model) retitled(ev dc.Event) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ev.Type == dc.EventWindowClosed {
		m.titles.Forget(ev.Window)
		return true
	}
	return m.titles.Moved(ev.Window, ev.Title)
}

func (m *Model) setUp(up bool) {
	m.mu.Lock()
	m.st.Up = up
	m.mu.Unlock()
	m.changed()
}

func applyAttention(items []dc.AttentionItem, action string, it dc.AttentionItem) []dc.AttentionItem {
	i := -1
	for idx, x := range items {
		if x.ID == it.ID {
			i = idx
			break
		}
	}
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
