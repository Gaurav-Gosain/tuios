package session

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const accessRecheckAfter = time.Second

type rightsClock struct {
	n  atomic.Uint64
	mu sync.Mutex
	ch chan struct{}
}

func (c *rightsClock) bump() {
	if c == nil {
		return
	}
	c.n.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ch != nil {
		close(c.ch)
		c.ch = nil
	}
}

func (d *Daemon) rightsChanged() {
	if d.manager != nil {
		d.manager.rights.bump()
	}
}

func (c *rightsClock) watch() (n uint64, changed <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ch == nil {
		c.ch = make(chan struct{})
	}
	return c.n.Load(), c.ch
}

var keepsResult = map[string]string{
	"set-pane-grants":     "it changes the rights, so it can take its own caller's, and it returns only the new rights",
	"set-lead-answers":    "it changes the rights, so it can take its own caller's, and it returns only the new rights",
	"let-lead-answer":     "it changes the rights, and it returns only IDs",
	"restrict-connection": "it changes the rights, so it can take its own caller's, and it returns only the new reach",
	"restrict-to-grants":  "it changes the rights, so it can take its own caller's, and it returns only the new rights",
	"remove-access":       "it changes the rights, so it can take its own caller's, and it returns only the list of rights",
	"apply-config":        "it changes the rights, so it can take its own caller's, and it returns only what the config changed",
	"apply-pairing":       "it changes the rights of one paired device, and it returns only those rights",
	"link-peer":           "it names the machine, and the policy of that machine starts after it",
	"kill-session":        "it can end the caller's own session, and it returns only the name",
	"rename-session":      "it can rename the caller's own session, and it returns only the names",
	"remove-worktree":     "it can end the caller's own session, and it returns only what it removed",
	"close-workspace":     "it ends its targets, and it returns only their IDs",
	"move-window":         "it can move the pane out of the caller's reach, and it returns only where the pane is",
	"close-window":        "it ends its target, and it returns only the ID",
	"respond":             "the answer uses up the right to answer that prompt, and it returns only what became of the answer",
	"set-fan-verdict":     "it ends the reach of the judge that calls it, and it returns only the verdict of the caller",
	"send-agent-message":  "the message is sent, and it returns only IDs and counts",
	"daemon-upgrade":      "the reply starts the handoff, and it returns only what the upgrade does",
}

type admission struct {
	verb   string
	params json.RawMessage
	window string
	rights uint64
	at     time.Time
}

func (d *Daemon) admission(verb string) admission {
	return admission{verb: verb, rights: d.manager.rights.n.Load(), at: time.Now()}
}

func (d *Daemon) answerVerb(cs *connState, a admission, entry verbEntry, params json.RawMessage) (any, *verbError) {
	a.params, a.window = params, d.heldTarget(cs, entry, params)
	result, verr := entry.handler(d, cs, params)
	if taken := d.accessTaken(cs, a); taken != nil {
		d.dropReply(cs)
		return nil, taken
	}
	d.holdStream(cs, a)
	return result, verr
}

func (d *Daemon) heldTarget(cs *connState, entry verbEntry, params json.RawMessage) string {
	if cs == nil {
		return ""
	}
	hasWindow := false
	for _, param := range entry.params {
		if param.Name == "window" {
			hasWindow = true
			break
		}
	}
	if !hasWindow {
		return ""
	}
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
	}
	if len(params) > 0 {
		_ = jsonx.Unmarshal(params, &p)
	}
	sess := d.findTargetSession(cs, p.Session)
	if sess == nil {
		return ""
	}
	if p.Window == "" && entry.stream != nil {
		return ""
	}
	return sess.windowIDOf(p.Window)
}

func (s *Session) windowIDOf(target string) string {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	if s.state == nil {
		return ""
	}
	if target == "" {
		id, _ := focusedWindowID(s.state)
		return id
	}
	i, err := findWindowStateIndex(s.state.Windows, target)
	if err != nil {
		return ""
	}
	return s.state.Windows[i].ID
}

func (d *Daemon) accessTaken(cs *connState, a admission) *verbError {
	if cs == nil || keepsResult[a.verb] != "" {
		return nil
	}
	if d.manager.rights.n.Load() == a.rights && time.Since(a.at) < accessRecheckAfter {
		return nil
	}
	verr := d.refusalNow(cs, a)
	if verr == nil {
		return nil
	}
	hint := &VerbHint{Detail: "What " + a.verb + " typed or started before that stays. Its result is not shown."}
	if verr.Hint != nil {
		hint.Verb, hint.Command, hint.Missing, hint.Table = verr.Hint.Verb, verr.Hint.Command, verr.Hint.Missing, verr.Hint.Table
	}
	return hintedVerbError(verr.Code, "the access changed while "+a.verb+" ran. "+verr.Message, hint)
}

func (d *Daemon) refusalNow(cs *connState, a admission) *verbError {
	m := map[string]json.RawMessage{}
	if len(a.params) > 0 {
		_ = jsonx.Unmarshal(a.params, &m)
	}
	str := func(name string) string {
		var s string
		if raw, ok := m[name]; ok {
			_ = jsonx.Unmarshal(raw, &s)
		}
		return s
	}
	if name := strings.TrimSpace(str("session")); name != "" {
		if sess, _ := d.manager.ResolveSession(name); sess == nil {
			delete(m, "session")
		}
	}
	if id := str("session_id"); id != "" && d.manager.GetSessionByID(id) == nil {
		delete(m, "session_id")
	}
	delete(m, "window")
	if holder := d.sessionHoldingWindow(a.window); holder != nil {
		m["window"] = mustJSON(a.window)
		if _, named := m["session"]; named {
			m["session"] = mustJSON(holder.Name())
		}
	}
	if _, verr := d.admitAccess(cs, a.verb, mustJSON(m), true); verr != nil {
		return verr
	}
	switch {
	case a.verb == "wait-for" && (str("condition") == waitFile || str("condition") == waitChanged) && str("path") != "":
		return d.fileWaitRefusal(cs, filepath.Clean(str("path")))
	case a.verb == "wait-dir" && str("dir") != "":
		return d.checkLinkRead(cs, filepath.Clean(str("dir")))
	}
	return nil
}

func (d *Daemon) dropReply(cs *connState) {
	if cs.replyFailed != nil {
		cs.replyFailed()
		cs.replyFailed = nil
	}
	if cs.abandon != nil {
		cs.abandon()
		cs.abandon = nil
	}
	cs.mu.Lock()
	sub := cs.pendingStream
	if sub != nil {
		cs.pendingStream, cs.eventSub, cs.streaming = nil, nil, false
	}
	cs.mu.Unlock()
	d.events.unsubscribe(sub)
}
