package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const maxConversations = 200

// Conversation is one ended agent conversation.
type Conversation struct {
	Harness string `json:"harness"`
	ID      string `json:"id"`
	Cwd     string `json:"cwd,omitempty"`
	Title   string `json:"title,omitempty"`
	Session string `json:"session,omitempty"`
	// Flags are the kept flags of the agent's command line, which the resume
	// command carries (resumeFlagsOf).
	Flags []string `json:"flags,omitempty"`
	Left  []string `json:"left,omitempty"`
	// Launch are the options start-agent gave the agent.
	Launch *AgentLaunch `json:"launch,omitempty"`
	// EndedAt is when it ended, in unix milliseconds.
	EndedAt int64 `json:"ended_at"`
}

const eventConversationEnded = "conversation-ended"

type conversationLog struct {
	mu     sync.Mutex
	loaded bool
	list   []Conversation
	file   fileSaver

	writesMu sync.Mutex
	tail     chan struct{}
	closed   bool
}

var conversationAddHook func()

func conversationsPath() string {
	return filepath.Join(getResurrectionDir(), "conversations", "ended.json")
}

func endedConversations(before lifecycleSnapshot, events []SessionEvent, moving, session string) []SessionEvent {
	var out []SessionEvent
	for _, ev := range events {
		if ev.Window == moving || !(ev.Type == EventWindowClosed || ev.Type == EventAgentState && ev.State == AgentStateNone.Name()) {
			continue
		}
		i, ok := before.find(len(before.windows), ev.Window)
		if !ok || before.windows[i].agentSession == "" {
			continue
		}
		w := &before.windows[i]
		out = append(out, SessionEvent{Type: eventConversationEnded, Window: w.id, conversation: &Conversation{
			Harness: w.convHarness, ID: w.agentSession, Cwd: w.cwd, Title: w.displayTitle(),
			Session: session, Flags: w.convFlags, Left: w.convLeft, Launch: w.convLaunch, EndedAt: time.Now().UnixMilli(),
		}})
	}
	return out
}

func (l *conversationLog) loadLocked() {
	if l.loaded {
		return
	}
	l.loaded = true
	if data, err := os.ReadFile(conversationsPath()); err == nil {
		if jsonx.Unmarshal(data, &l.list) != nil {
			l.list = nil
			return
		}
		dirty := false
		for i := range l.list {
			if l.list[i].cleanOptions() {
				dirty = true
			}
		}
		if dirty {
			l.saveLocked()
		}
	}
}

func (l *conversationLog) saveLocked() {
	data, err := jsonx.Marshal(l.list)
	if err != nil {
		return
	}
	l.file.save(conversationsPath(), data)
}

func (l *conversationLog) add(c Conversation) {
	if c.Harness == "" || c.ID == "" {
		return
	}
	if conversationAddHook != nil {
		conversationAddHook()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()
	c.cleanOptions()
	for _, prev := range l.list {
		if prev.Harness == c.Harness && prev.ID == c.ID && prev.EndedAt > c.EndedAt {
			return
		}
	}
	l.dropLocked(c.Harness, c.ID)
	l.list = append(l.list, Conversation{})
	copy(l.list[1:], l.list)
	l.list[0] = c
	l.list = l.list[:min(len(l.list), maxConversations)]
	l.saveLocked()
}

func (l *conversationLog) addLater(c Conversation) {
	l.writesMu.Lock()
	defer l.writesMu.Unlock()
	if l.closed {
		return
	}
	prev, done := l.tail, make(chan struct{})
	l.tail = done
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		l.add(c)
	}()
}

func (l *conversationLog) close() {
	l.writesMu.Lock()
	l.closed = true
	l.writesMu.Unlock()
}

func (l *conversationLog) addedBy(deadline time.Time) bool {
	l.writesMu.Lock()
	done := l.tail
	l.writesMu.Unlock()
	if done == nil {
		return true
	}
	select {
	case <-done:
		return true
	case <-time.After(time.Until(deadline)):
		return false
	}
}

//go:noinline
func (l *conversationLog) dropLocked(harness, id string) bool {
	kept := l.list[:0]
	for _, o := range l.list {
		if o.ID != id || harness != "" && o.Harness != harness {
			kept = append(kept, o)
		}
	}
	clear(l.list[len(kept):])
	gone := len(kept) != len(l.list)
	l.list = kept
	return gone
}

func (l *conversationLog) forget(harness, id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()
	if !l.dropLocked(harness, id) {
		return false
	}
	l.saveLocked()
	return true
}

func (l *conversationLog) find(harness, id string) (Conversation, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()
	for _, c := range l.list {
		if c.ID == id && (harness == "" || c.Harness == harness) {
			return c, true
		}
	}
	return Conversation{}, false
}

func (d *Daemon) verbListConversations(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Harness string `json:"harness"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	live := map[string]bool{}
	for _, s := range d.manager.AllSessions() {
		for _, w := range s.GetState().Windows {
			if w.AgentSessionID != "" && w.AgentHarness != "" {
				live[resumeHarnessOf(w)+"\x00"+w.AgentSessionID] = true
			}
		}
	}
	d.conversations.mu.Lock()
	d.conversations.loadLocked()
	out := make([]Conversation, 0, len(d.conversations.list))
	for _, c := range d.conversations.list {
		if (p.Harness == "" || c.Harness == p.Harness) && !live[c.Harness+"\x00"+c.ID] {
			out = append(out, c)
		}
	}
	d.conversations.mu.Unlock()
	return map[string]any{"type": "conversation_list", "conversations": out}, nil
}

func (d *Daemon) verbForgetConversation(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Harness string `json:"harness"`
		ID      string `json:"id"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.ID == "" {
		return nil, invalidParam("id", "forget-conversation needs id: a conversation id from list-conversations.")
	}
	l := &d.conversations
	deadline := time.Now().Add(saveReplyWait)
	if !l.addedBy(deadline) {
		return nil, newVerbError(ErrVerbBusy, "TUIOS is still recording a conversation. Try again when the save finishes.")
	}
	forgotten := l.forget(p.Harness, p.ID)
	l.file.retry()
	if !l.file.savedBy(deadline) {
		return nil, newVerbError(ErrVerbCommandFailed, "The conversation can return after a restart. Check the disk and repeat the command.")
	}
	return map[string]any{"type": "conversation_forgotten", "id": p.ID, "forgotten": forgotten}, nil
}
