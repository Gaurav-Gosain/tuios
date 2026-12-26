package session

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Event type discriminators carried in a stream event's "type" field.
// daemonclient documents each one.
const (
	EventWindowCreated        = daemonclient.EventWindowCreated
	EventWindowClosed         = daemonclient.EventWindowClosed
	EventWindowExit           = daemonclient.EventWindowExit
	EventWindowRetitled       = daemonclient.EventWindowRetitled
	EventWindowFocused        = daemonclient.EventWindowFocused
	EventWindowMoved          = daemonclient.EventWindowMoved
	EventWindowMinimized      = daemonclient.EventWindowMinimized
	EventWindowRestored       = daemonclient.EventWindowRestored
	EventWorkspaceSwitched    = daemonclient.EventWorkspaceSwitched
	EventWorkspaceRenamed     = daemonclient.EventWorkspaceRenamed
	EventWindowForeground     = daemonclient.EventWindowForeground
	EventWindowCwd            = daemonclient.EventWindowCwd
	EventLayoutChanged        = daemonclient.EventLayoutChanged
	EventAgentState           = daemonclient.EventAgentState
	EventAgentSeen            = daemonclient.EventAgentSeen
	EventAgentMeta            = daemonclient.EventAgentMeta
	EventAgentMessage         = daemonclient.EventAgentMessage
	EventOutput               = daemonclient.EventOutput
	EventBell                 = daemonclient.EventBell
	EventNotification         = daemonclient.EventNotification
	EventModeChanged          = daemonclient.EventModeChanged
	EventSessionCreated       = daemonclient.EventSessionCreated
	EventDaemonUpgraded       = daemonclient.EventDaemonUpgraded
	EventSessionClosed        = daemonclient.EventSessionClosed
	EventSessionLabelled      = daemonclient.EventSessionLabelled
	EventGap                  = daemonclient.EventGap
	EventClientSessionChanged = daemonclient.EventClientSessionChanged
	EventAttention            = daemonclient.EventAttention
	EventHostChanged          = daemonclient.EventHostChanged
	EventWorktreeRemoved      = daemonclient.EventWorktreeRemoved
	EventPrompt               = daemonclient.EventPrompt
	EventCommandStarted       = daemonclient.EventCommandStarted
	EventCommandFinished      = daemonclient.EventCommandFinished
	EventAgentActivity        = daemonclient.EventAgentActivity
	EventTranscript           = daemonclient.EventTranscript
	EventTransfer             = daemonclient.EventTransfer
	EventTransferProgress     = daemonclient.EventTransferProgress
	EventTransferFile         = daemonclient.EventTransferFile
	EventTML                  = daemonclient.EventTML
	EventTMLSurface           = daemonclient.EventTMLSurface
	EventTaskClaimed          = daemonclient.EventTaskClaimed
	EventTaskFinished         = daemonclient.EventTaskFinished
	EventTaskChanged          = daemonclient.EventTaskChanged
	EventFanVerdict           = daemonclient.EventFanVerdict
	EventOptionSet            = daemonclient.EventOptionSet
	EventKeepAwake            = daemonclient.EventKeepAwake
	EventTheme                = daemonclient.EventTheme
	EventPluginUI             = daemonclient.EventPluginUI
	EventSubscribed           = daemonclient.EventSubscribed
	EventSubscriptionEnded    = daemonclient.EventSubscriptionEnded
)

const defaultEventQueue = 256

const maxEventQueue = 4096

const defaultEventRing = 4096

// Reasons a gap marker carries. A gap without a reason predates them; readers
// should treat an unknown or missing reason as "resync".
const (
	// GapOverflow: the subscriber's queue was full and events were dropped.
	GapOverflow = "overflow"
	// GapEvicted: a resume asked for events the replay ring no longer holds.
	GapEvicted = "evicted"
	// GapBootChanged: a resume named a boot id from another daemon start, or
	// a seq this daemon has not reached, so the numbering is not comparable.
	GapBootChanged = "boot_changed"
	// GapNotRetained: a resume's filter admits output events, and output
	// events are not kept for replay, so some may be missing.
	GapNotRetained = "not_retained"
)

// EndedAccess is the reason a subscription-ended line carries when the caller
// may not subscribe any more: its grants, its link policy or its reach changed.
const EndedAccess = "access_changed"

type streamEvent struct {
	Seq        uint64              `json:"seq,omitempty"`
	Type       string              `json:"type"`
	Session    string              `json:"session,omitempty"`
	Window     string              `json:"window,omitempty"`
	PTYID      string              `json:"pty_id,omitempty"`
	Title      string              `json:"title,omitempty"`
	ClientID   string              `json:"client_id,omitempty"`
	PID        int                 `json:"pid,omitempty"`
	Attached   *bool               `json:"attached,omitempty"`
	Body       string              `json:"body,omitempty"`
	Bytes      int                 `json:"bytes,omitempty"`
	Mode       string              `json:"mode,omitempty"`
	Enabled    bool                `json:"enabled,omitempty"`
	State      string              `json:"state,omitempty"`
	Workspace  int                 `json:"workspace,omitempty"`
	Dropped    uint64              `json:"dropped,omitempty"`
	Reason     string              `json:"reason,omitempty"`
	BootID     string              `json:"boot_id,omitempty"`
	Time       int64               `json:"time,omitempty"`
	Action     string              `json:"action,omitempty"`
	Attention  *AttentionItem      `json:"attention,omitempty"`
	Host       string              `json:"host,omitempty"`
	Status     string              `json:"status,omitempty"`
	Cmdline    string              `json:"cmdline,omitempty"`
	ExitCode   *int                `json:"exit_code,omitempty"`
	DurationMS int64               `json:"duration_ms,omitempty"`
	CommandSeq uint64              `json:"command_seq,omitempty"`
	Entry      *AgentActivityEntry `json:"entry,omitempty"`
	Cursor     string              `json:"cursor,omitempty"`
	Transfer   *TransferRow        `json:"transfer,omitempty"`
	File       *TransferFile       `json:"file,omitempty"`
	TML        *TMLEvent           `json:"tml,omitempty"`
	TMLSurface *TMLSurfaceEvent    `json:"tml_surface,omitempty"`
	Task       *TaskRow            `json:"task,omitempty"`
	Key        string              `json:"key,omitempty"`
	Value      string              `json:"value,omitempty"`
	Dispatch   *DispatchStatus     `json:"dispatch,omitempty"`
	Working    *int                `json:"working,omitempty"`
	Path       string              `json:"path,omitempty"`
	Theme      *ThemeEvent         `json:"theme,omitempty"`
	Hold       *HoldRow            `json:"hold,omitempty"`
	PluginUI   *PluginUIEvent      `json:"plugin_ui,omitempty"`

	relayed bool
	encoded []byte
}

// SessionEvent is the source-side event a Session emits through its event sink.
// The daemon's sink wrapper adds the session name, sequence number, and time
// before publishing to the hub. Window/PTYID are filled in by the per-PTY emitter
// or the window op that raises the event.
type SessionEvent struct {
	Type    string
	Window  string
	PTYID   string
	Title   string
	Body    string
	Bytes   int
	Mode    string
	Enabled bool
	State   string
	// Reason is why an agent-state event's State is not the state the agent
	// gave: AgentReasonSilent, or empty. See agent_silent.go.
	Reason    string
	Workspace int
	// The command fields of the prompt and command events. See streamEvent.
	Cmdline    string
	ExitCode   *int
	DurationMS int64
	CommandSeq uint64
	// Cursor is a transcript event's cursor. See streamEvent.
	Cursor string

	agentQuiet        bool
	agentTalked       bool
	fullScreen        bool
	hookTitle         string
	hookWorkspace     int
	hookPrevState     string
	hookPrevWorkspace int
	hookHarness       string
	hookMessage       string
	hookProgram       bool

	hookKind                       string
	completionSeq                  uint64
	prevCompletionSeq              uint64
	hookWorktree, hookAgentSession string
	hookRoot                       string
	hookRunDir                     string
	link                           childLink
	taskRow                        *TaskRow
	taskReason                     string
	conversation                   *Conversation
}

const eventCompletionSeen = "completion-seen"

const eventCompletionUnseen = "completion-unseen"

const eventAttentionDetail = "attention-detail"

const eventAgentHarness = "agent-harness"

const eventPaneFocused = "pane-focused"

const eventTaskReleased = "task-released"

const eventProgramStatus = "program-status"

type eventFilter struct {
	session string
	sess    *Session
	window  string
	ptyID   string
	types   map[string]bool
	hosts   bool
	surface string
}

func (f eventFilter) match(ev streamEvent) bool {
	if ev.Host != "" && !f.hosts {
		if ev.relayed || f.session != "" || f.window != "" || f.ptyID != "" {
			return false
		}
	}
	follows := ev.Host == "" && ((f.window != "" && ev.Window == f.window) || (f.ptyID != "" && ev.PTYID == f.ptyID))
	if f.sess != nil {
		if ev.Session != f.sess.Name() && !follows {
			return false
		}
	} else if f.session != "" && ev.Session != f.session && !follows {
		return false
	}
	if f.window != "" && ev.Window != f.window {
		return false
	}
	if f.ptyID != "" && ev.PTYID != f.ptyID {
		return false
	}
	if len(f.types) > 0 && !f.types[ev.Type] {
		return false
	}
	if f.surface != "" && (ev.TML == nil || ev.TML.Surface != f.surface) {
		return false
	}
	if len(f.types) == 0 && optInEventTypes[ev.Type] {
		return false
	}
	return true
}

var optInEventTypes = map[string]bool{EventLayoutChanged: true, EventWindowForeground: true, EventWindowCwd: true, EventAgentMeta: true, EventAgentActivity: true, EventTranscript: true, EventTransferProgress: true, EventTransferFile: true, EventTML: true, EventTMLSurface: true, EventOptionSet: true, EventTheme: true, EventPluginUI: true}

func (f eventFilter) admitsOutput() bool {
	return len(f.types) == 0 || f.types[EventOutput]
}

type eventSub struct {
	ch       chan streamEvent
	filter   eventFilter
	dropped  atomic.Uint64
	stop     chan struct{}
	stopOnce sync.Once

	preface []streamEvent
	access  *streamAccess
}

func (s *eventSub) close() {
	s.stopOnce.Do(func() { close(s.stop) })
}

type eventHub struct {
	mu         sync.Mutex
	seq        uint64
	bootID     string
	subs       map[*eventSub]struct{}
	outputSubs int

	ring              []streamEvent
	ringCap           int
	ringStart         int
	evictedSeq        uint64
	lastOutputSeq     uint64
	lastActivitySeq   uint64
	lastTranscriptSeq uint64
	lastProgressSeq   uint64
	lastFileSeq       uint64
	lastLayoutSeq     uint64
	lastTMLSeq        uint64
	lastTMLSurfaceSeq uint64
}

func newEventHub() *eventHub {
	return newEventHubSize(defaultEventRing)
}

func newEventHubSize(ringSize int) *eventHub {
	if ringSize < 1 {
		ringSize = 1
	}
	return &eventHub{
		subs:    make(map[*eventSub]struct{}),
		bootID:  newBootID(),
		ringCap: ringSize,
	}
}

func newBootID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

type resumePoint struct {
	afterSeq uint64
	bootID   string
}

type errResumeAhead struct{ afterSeq, current uint64 }

func (e errResumeAhead) Error() string {
	return "after_seq " + strconv.FormatUint(e.afterSeq, 10) +
		" is ahead of this daemon's seq " + strconv.FormatUint(e.current, 10)
}

func (h *eventHub) subscribe(filter eventFilter, bufSize int) *eventSub {
	sub, _, _ := h.subscribeFrom(filter, bufSize, nil)
	return sub
}

func (h *eventHub) subscribeFrom(filter eventFilter, bufSize int, from *resumePoint) (*eventSub, uint64, error) {
	if bufSize <= 0 {
		bufSize = defaultEventQueue
	}
	bufSize = min(bufSize, maxEventQueue)
	sub := &eventSub{
		ch:     make(chan streamEvent, bufSize),
		filter: filter,
		stop:   make(chan struct{}),
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if from != nil {
		if from.bootID == h.bootID && from.afterSeq > h.seq {
			return nil, 0, errResumeAhead{afterSeq: from.afterSeq, current: h.seq}
		}
		sub.preface = h.replayLocked(filter, *from)
	}
	h.subs[sub] = struct{}{}
	if filter.admitsOutput() {
		h.outputSubs++
	}
	return sub, h.seq, nil
}

func (h *eventHub) replayLocked(filter eventFilter, from resumePoint) []streamEvent {
	gap := func(reason string) streamEvent {
		return streamEvent{Type: EventGap, Reason: reason, BootID: h.bootID}
	}
	if (from.bootID != "" && from.bootID != h.bootID) || from.afterSeq > h.seq {
		return []streamEvent{gap(GapBootChanged)}
	}
	var out []streamEvent
	switch {
	case from.afterSeq < h.evictedSeq:
		out = append(out, gap(GapEvicted))
	case filter.admitsOutput() && h.lastOutputSeq > from.afterSeq,
		filter.types[EventAgentActivity] && h.lastActivitySeq > from.afterSeq,
		filter.types[EventTranscript] && h.lastTranscriptSeq > from.afterSeq,
		filter.types[EventTransferProgress] && h.lastProgressSeq > from.afterSeq,
		filter.types[EventTransferFile] && h.lastFileSeq > from.afterSeq,
		filter.types[EventLayoutChanged] && h.lastLayoutSeq > from.afterSeq,
		filter.types[EventTML] && h.lastTMLSeq > from.afterSeq,
		filter.types[EventTMLSurface] && h.lastTMLSurfaceSeq > from.afterSeq:
		out = append(out, gap(GapNotRetained))
	}
	for i := range len(h.ring) {
		ev := h.ring[(h.ringStart+i)%len(h.ring)]
		if ev.Seq > from.afterSeq && filter.match(ev) {
			out = append(out, ev)
		}
	}
	return out
}

func (h *eventHub) retain(ev streamEvent) {
	switch ev.Type {
	case EventOutput:
		h.lastOutputSeq = ev.Seq
		return
	case EventAgentActivity:
		h.lastActivitySeq = ev.Seq
		return
	case EventTranscript:
		h.lastTranscriptSeq = ev.Seq
		return
	case EventTransferProgress:
		h.lastProgressSeq = ev.Seq
		return
	case EventTransferFile:
		h.lastFileSeq = ev.Seq
		return
	case EventLayoutChanged:
		h.lastLayoutSeq = ev.Seq
		return
	case EventTML:
		h.lastTMLSeq = ev.Seq
		return
	case EventTMLSurface:
		h.lastTMLSurfaceSeq = ev.Seq
		return
	}
	if len(h.ring) == h.ringCap {
		h.evictedSeq = h.ring[h.ringStart].Seq
		h.ring[h.ringStart] = ev
		h.ringStart = (h.ringStart + 1) % len(h.ring)
		return
	}
	if len(h.ring) == cap(h.ring) {
		grown := make([]streamEvent, len(h.ring), min(max(2*cap(h.ring), 16), h.ringCap))
		copy(grown, h.ring)
		h.ring = grown
	}
	h.ring = append(h.ring, ev)
}

func (h *eventHub) bootIdentity() string {
	return h.bootID
}

func (h *eventHub) unsubscribe(sub *eventSub) {
	if sub == nil {
		return
	}
	h.mu.Lock()
	if _, ok := h.subs[sub]; ok {
		delete(h.subs, sub)
		if sub.filter.admitsOutput() {
			h.outputSubs--
		}
	}
	h.mu.Unlock()
	sub.close()
}

func (h *eventHub) currentSeq() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seq
}

func (h *eventHub) publish(ev streamEvent) {
	h.mu.Lock()
	h.seq++
	ev.Seq = h.seq
	ev.BootID = h.bootID
	if ev.Time == 0 {
		ev.Time = time.Now().UnixNano()
	}
	if ev.Type == EventOutput && h.outputSubs == 0 {
		h.lastOutputSeq = ev.Seq
		h.mu.Unlock()
		return
	}
	h.retain(ev)
	var matchedBuf [8]*eventSub
	matched := matchedBuf[:0]
	for sub := range h.subs {
		if sub.filter.match(ev) {
			matched = append(matched, sub)
		}
	}
	if len(matched) >= 2 && ev.Type != EventOutput {
		if b, err := appendEventLine(nil, ev); err == nil {
			ev.encoded = b
		}
	}
	for _, sub := range matched {
		select {
		case sub.ch <- ev:
		default:
			sub.dropped.Add(1)
		}
	}
	h.mu.Unlock()
}
