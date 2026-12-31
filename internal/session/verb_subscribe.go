package session

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/charmbracelet/x/ansi"
)

const defaultWaitTimeout = 30 * time.Second

const maxWaitTimeoutMS = 24 * 60 * 60 * 1000

func (d *Daemon) waitDeadline(cs *connState, timeout time.Duration) (context.Context, func()) {
	ctx, cancel := context.WithTimeout(d.ctx, timeout)
	if cs == nil {
		return ctx, cancel
	}
	gone, stop := watchPeerClose(cs.conn)
	if gone != nil || cs.hostedEnded != nil {
		go func() {
			select {
			case <-cs.hostedEnded:
			case <-gone:
			case <-ctx.Done():
			}
			cancel()
		}()
	}
	return ctx, func() {
		cancel()
		stop()
	}
}

const defaultIdleWindow = 500 * time.Millisecond

const waitOutputMinGap = 50 * time.Millisecond

const waitOutputCostGaps = 2

const waitOutputMaxGap = 500 * time.Millisecond

var waitOutputCaptured atomic.Pointer[func(time.Duration)]

const newOutputCarry = 64 << 10

func (d *Daemon) verbSubscribe(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session  string   `json:"session"`
		Window   string   `json:"window"`
		Types    []string `json:"types"`
		Queue    int      `json:"queue"`
		AfterSeq *uint64  `json:"after_seq"`
		BootID   string   `json:"boot_id"`
		Hosts    bool     `json:"hosts"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.BootID != "" && p.AfterSeq == nil {
		return nil, invalidParam("boot_id", "boot_id only means something with after_seq: pass the seq the stream last delivered under that boot id")
	}

	cs.mu.Lock()
	if cs.streaming {
		cs.mu.Unlock()
		return nil, verbErrVerb(ErrVerbInvalidRequest, "connection is already subscribed", "unsubscribe", "One event stream per connection. Call unsubscribe first, or open a second connection for the second filter.")
	}
	cs.mu.Unlock()

	filter := eventFilter{session: p.Session, window: p.Window, hosts: p.Hosts}
	if p.Session != "" {
		if live := d.manager.GetSession(p.Session); live != nil {
			filter.sess = live
		}
	}
	if !cs.viaLink {
		if verr := checkEventTypes(p.Types); verr != nil {
			return nil, verr
		}
	}
	if len(p.Types) > 0 {
		filter.types = make(map[string]bool, len(p.Types))
		for _, t := range p.Types {
			filter.types[t] = true
		}
	}

	var from *resumePoint
	if p.AfterSeq != nil {
		from = &resumePoint{afterSeq: *p.AfterSeq, bootID: p.BootID}
	}
	sub, baseline, err := d.events.subscribeFrom(filter, p.Queue, from)
	if err != nil {
		return nil, verbErrParam(ErrVerbInvalidParams, err.Error(), "after_seq", "Pass the seq of the last event the stream delivered. A seq this daemon has not reached yet cannot have been delivered under this boot id.")
	}

	if filter.types[EventPluginUI] {
		sub.preface = append(sub.preface, d.pluginUIEvent("", ""))
	}

	cs.mu.Lock()
	cs.eventSub = sub
	cs.pendingStream = sub
	cs.streaming = true
	cs.mu.Unlock()

	ack := map[string]any{"type": EventSubscribed, "seq": baseline, "boot_id": d.events.bootIdentity()}
	if from != nil {
		replayed := 0
		for _, ev := range sub.preface {
			if ev.Type != EventGap && d.eventInScope(cs, ev) {
				replayed++
			}
		}
		ack["replayed"] = replayed
	}
	return ack, nil
}

func (d *Daemon) verbUnsubscribe(cs *connState, _ json.RawMessage) (any, *verbError) {
	cs.mu.Lock()
	sub := cs.eventSub
	cs.mu.Unlock()
	if sub == nil {
		return nil, verbErrVerb(ErrVerbInvalidRequest, "connection is not subscribed", "subscribe", "There is no event stream on this connection to close.")
	}
	sub.close()
	return map[string]any{"type": "unsubscribed"}, nil
}

func (d *Daemon) startPendingStream(cs *connState) {
	cs.mu.Lock()
	sub := cs.pendingStream
	cs.pendingStream = nil
	cs.mu.Unlock()
	if sub == nil {
		return
	}
	if !d.goTracked(func() { d.streamEvents(cs, sub) }) {
		d.events.unsubscribe(sub)
	}
}

func (d *Daemon) streamEvents(cs *connState, sub *eventSub) {
	defer d.events.unsubscribe(sub)
	defer func() {
		cs.mu.Lock()
		if cs.eventSub == sub {
			cs.eventSub = nil
			cs.streaming = false
		}
		cs.mu.Unlock()
	}()

	if sub.crew != nil {
		d.streamCrew(cs, sub)
		return
	}

	for _, ev := range sub.preface {
		if d.endStream(cs, sub) {
			return
		}
		if !d.eventInScope(cs, ev) {
			continue
		}
		if err := d.writeEventLine(cs, ev); err != nil {
			cs.drop()
			return
		}
	}
	sub.preface = nil

	var lineBuf []byte
	var deadlineSet time.Time

	writeBatch := func() error {
		if len(lineBuf) == 0 {
			return nil
		}
		cs.sendMu.Lock()
		now := time.Now()
		if now.Sub(deadlineSet) >= time.Second {
			_ = cs.conn.SetWriteDeadline(now.Add(10 * time.Second))
			deadlineSet = now
		}
		_, werr := cs.conn.Write(lineBuf)
		cs.sendMu.Unlock()
		lineBuf = lineBuf[:0]
		return werr
	}

	appendEv := func(ev streamEvent) error {
		var err error
		lineBuf, err = appendEventLine(lineBuf, ev)
		return err
	}

	for {
		select {
		case <-cs.done:
			return
		case <-d.ctx.Done():
			return
		case <-sub.stop:
			return
		case <-sub.access.changes():
			if d.endStream(cs, sub) {
				return
			}
		case ev := <-sub.ch:
			if d.endStream(cs, sub) {
				return
			}
			lineBuf = lineBuf[:0]
			if d.eventInScope(cs, ev) {
				if dropped := sub.dropped.Swap(0); dropped > 0 {
					if err := appendEv(streamEvent{Type: EventGap, Dropped: dropped, Reason: GapOverflow, BootID: d.events.bootIdentity()}); err != nil {
						cs.drop()
						return
					}
				}
				if err := appendEv(ev); err != nil {
					cs.drop()
					return
				}
			}
			for n := 0; n < 63 && len(lineBuf) < 32*1024; n++ {
				select {
				case next := <-sub.ch:
					if d.endStream(cs, sub) {
						return
					}
					if !d.eventInScope(cs, next) {
						continue
					}
					if dropped := sub.dropped.Swap(0); dropped > 0 {
						if err := appendEv(streamEvent{Type: EventGap, Dropped: dropped, Reason: GapOverflow, BootID: d.events.bootIdentity()}); err != nil {
							cs.drop()
							return
						}
					}
					if err := appendEv(next); err != nil {
						cs.drop()
						return
					}
				default:
					n = 64
				}
			}
			if err := writeBatch(); err != nil {
				cs.drop()
				return
			}
		}
	}
}

func isPlainJSONASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c >= 0x7f || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			return false
		}
	}
	return true
}

func appendEventLine(dst []byte, ev streamEvent) ([]byte, error) {
	if len(ev.encoded) > 0 {
		return append(dst, ev.encoded...), nil
	}
	if ev.Type == EventOutput && ev.Host == "" &&
		isPlainJSONASCII(ev.Session) && isPlainJSONASCII(ev.Window) &&
		isPlainJSONASCII(ev.PTYID) && isPlainJSONASCII(ev.BootID) {
		dst = append(dst, '{')
		if ev.Seq != 0 {
			dst = append(dst, `"seq":`...)
			dst = strconv.AppendUint(dst, ev.Seq, 10)
			dst = append(dst, ',')
		}
		dst = append(dst, `"type":"output"`...)
		if ev.Session != "" {
			dst = append(dst, `,"session":"`...)
			dst = append(dst, ev.Session...)
			dst = append(dst, '"')
		}
		if ev.Window != "" {
			dst = append(dst, `,"window":"`...)
			dst = append(dst, ev.Window...)
			dst = append(dst, '"')
		}
		if ev.PTYID != "" {
			dst = append(dst, `,"pty_id":"`...)
			dst = append(dst, ev.PTYID...)
			dst = append(dst, '"')
		}
		if ev.Bytes != 0 {
			dst = append(dst, `,"bytes":`...)
			dst = strconv.AppendInt(dst, int64(ev.Bytes), 10)
		}
		if ev.BootID != "" {
			dst = append(dst, `,"boot_id":"`...)
			dst = append(dst, ev.BootID...)
			dst = append(dst, '"')
		}
		if ev.Time != 0 {
			dst = append(dst, `,"time":`...)
			dst = strconv.AppendInt(dst, ev.Time, 10)
		}
		dst = append(dst, "}\n"...)
		return dst, nil
	}
	return appendJSONLine(dst, ev)
}

func appendJSONLine(dst []byte, ev any) ([]byte, error) {
	data, err := jsonx.Marshal(ev)
	if err != nil {
		return dst, err
	}
	dst = append(dst, escapeC1(data)...)
	dst = append(dst, '\n')
	return dst, nil
}

func (d *Daemon) writeEventLine(cs *connState, ev streamEvent) error {
	data, err := appendEventLine(nil, ev)
	if err != nil {
		return err
	}
	return writeStreamLine(cs, data)
}

func writeStreamLine(cs *connState, data []byte) error {
	cs.sendMu.Lock()
	defer cs.sendMu.Unlock()
	_ = cs.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, werr := cs.conn.Write(data)
	return werr
}

type waitParams struct {
	Condition  string            `json:"condition"`
	Session    string            `json:"session"`
	Window     string            `json:"window"`
	Pattern    string            `json:"pattern"`
	Source     string            `json:"source"`
	New        bool              `json:"new"`
	Until      string            `json:"until"`
	Idle       int               `json:"idle"`
	Thread     uint64            `json:"thread"`
	Timeout    int               `json:"timeout"`
	AnySession bool              `json:"any_session"`
	CommandSeq *uint64           `json:"command_seq"`
	CommandID  json.RawMessage   `json:"command_id"`
	Select     string            `json:"select"`
	Every      bool              `json:"every"`
	Under      string            `json:"under"`
	Name       string            `json:"name"`
	Pid        int               `json:"pid"`
	Path       string            `json:"path"`
	Conditions []json.RawMessage `json:"conditions"`
	After      string            `json:"after"`
}

func (d *Daemon) verbWaitFor(cs *connState, params json.RawMessage) (any, *verbError) {
	var p waitParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Timeout < 0 || p.Timeout > maxWaitTimeoutMS {
		return nil, invalidParam("timeout", fmt.Sprintf("timeout is milliseconds from 1 to %d (24 hours)", maxWaitTimeoutMS))
	}
	timeout := defaultWaitTimeout
	if p.Timeout > 0 {
		timeout = time.Duration(p.Timeout) * time.Millisecond
	}
	conditions := p.Conditions
	if p.Condition != "any" {
		conditions = []json.RawMessage{params}
	} else if p.CommandID != nil {
		return nil, invalidParam("command_id", "Put command_id on the command-finished condition.")
	} else if len(conditions) < 2 || len(conditions) > 32 {
		return nil, invalidParam("conditions", "Give 2 to 32 conditions.")
	}
	ctx, stop := d.waitDeadline(cs, timeout)
	hide := func() {}
	defer func() {
		stop()
		hide()
	}()
	_, changed := d.manager.rights.watch()
	pendingOutput := 0
	waits := make([]waitFunc, len(conditions))
	access := make([]admission, len(conditions))
	names := make([]string, len(conditions))
	for i, raw := range conditions {
		a := d.admission("wait-for")
		entry, admitted, verr := d.admitVerb(cs, "wait-for", raw)
		if verr != nil {
			return nil, verr
		}
		a.params, a.window = admitted, d.heldTarget(cs, entry, admitted)
		access[i] = a
		var child waitParams
		if verr := decodeParams(admitted, &child); verr != nil {
			return nil, verr
		}
		if len(conditions) > 1 && child.Timeout != 0 {
			return nil, invalidParam("timeout", "Set the timeout once for the whole wait.")
		}
		names[i] = child.Condition
		if child.Condition == "window-output" {
			pendingOutput++
		}
		waits[i], verr = d.prepareWait(ctx, cs, child)
		if verr != nil {
			return nil, verr
		}
	}

	hide = d.showPaneWait(cs, names...)
	type answer struct {
		index int
		value any
		err   *verbError
	}
	answers := make(chan answer, len(waits))
	for i, wait := range waits {
		if !d.goTracked(func() {
			if ctx.Err() != nil {
				answers <- answer{index: i, err: newVerbError(ErrVerbTimeout, "The wait ended. Try again.")}
				return
			}
			v, err := wait()
			answers <- answer{i, v, err}
		}) {
			return nil, newVerbError(ErrVerbInternal, "daemon is shutting down")
		}
	}
	for {
		select {
		case <-d.ctx.Done():
			return nil, newVerbError(ErrVerbInternal, "daemon is shutting down")
		case <-changed:
			_, changed = d.manager.rights.watch()
			for _, a := range access {
				if verr := d.accessTaken(cs, a); verr != nil {
					return nil, verr
				}
			}
		case res := <-answers:
			if d.ctx.Err() != nil {
				return nil, newVerbError(ErrVerbInternal, "daemon is shutting down")
			}
			if res.err != nil && res.err.Code == ErrVerbTimeout && len(waits) > 1 {
				if names[res.index] == "window-output" {
					pendingOutput--
				}
				if pendingOutput > 0 {
					continue
				}
				return nil, newVerbError(ErrVerbTimeout, "No condition matched before the timeout. Increase the timeout or check the conditions.")
			}
			if res.err != nil {
				return nil, res.err
			}
			if verr := d.accessTaken(cs, access[res.index]); verr != nil {
				return nil, verr
			}
			if len(waits) > 1 {
				res.value.(map[string]any)["index"] = res.index
			}
			return res.value, nil
		}
	}
}

type waitFunc func() (any, *verbError)

func (d *Daemon) prepareWait(ctx context.Context, cs *connState, p waitParams) (waitFunc, *verbError) {
	deadline := ctx.Done()
	if p.Conditions != nil || p.Condition == "any" {
		return nil, invalidParam("conditions", "Use conditions only with any. Do not nest waits.")
	}
	var id string
	if p.CommandID != nil {
		if p.Condition != waitCommandFinished || p.Window == "" || p.CommandSeq != nil || jsonx.Unmarshal(p.CommandID, &id) != nil || id == "" {
			return nil, invalidParam("command_id", "Give one command ID with command-finished and a window. Omit command_seq.")
		}
	}
	if p.After != "" && p.Condition != waitChanged && p.Condition != waitPid {
		return nil, invalidParam("after", "Use after only with file-changed or pid.")
	}
	if p.New && p.Condition != "window-output" {
		return nil, invalidParam("new", "new only applies to the window-output condition")
	}
	if p.Name != "" && p.Condition != "hold-released" {
		return nil, invalidParam("name", "name only applies to the hold-released condition")
	}
	if p.Pid != 0 && p.Condition != waitPid {
		return nil, invalidParam("pid", "pid only applies to the pid condition")
	}
	if p.Path != "" && p.Condition != waitFile && p.Condition != waitChanged {
		return nil, invalidParam("path", "path only applies to the file condition")
	}
	if p.Every && p.Select == "" {
		return nil, invalidParam("every", "every applies to a wait with select: it waits for every pane the selector matches")
	}
	if p.Under != "" && p.Select == "" {
		return nil, invalidParam("under", "under applies to a wait with select: it keeps the panes the selector matches to the ones that window started")
	}
	if p.Select != "" {
		if verr := refuseSelectFromHostedPane(cs); verr != nil {
			return nil, verr
		}
		if p.Condition != "agent-state" {
			return nil, invalidParam("select", "select only applies to the agent-state condition")
		}
		if p.Session != "" || p.Window != "" || p.AnySession {
			return nil, invalidParam("select", "select watches the panes it matches in every session, so it takes no session, window or any_session. Put a session: term in the selector instead")
		}
	}
	if p.AnySession {
		if p.Condition != "agent-state" {
			return nil, invalidParam("any_session", "any_session only applies to the agent-state condition")
		}
		if p.Session != "" || p.Window != "" {
			return nil, invalidParam("any_session", "any_session watches every session, so it takes no session or window. Drop one or the other")
		}
	}
	if p.Window != "" && p.Condition != "window-exit" && p.Condition != "session-exists" {
		if verr := d.endedPaneRefusal(cs, p.Session, p.Window); verr != nil {
			return nil, verr
		}
	}

	switch p.Condition {
	case "session-exists":
		if p.Session == "" {
			return nil, invalidParam("session", "session is required for the session-exists condition")
		}
		return func() (any, *verbError) { return d.waitSessionExists(p.Session, deadline) }, nil
	case "window-output", "window-exit", "window-idle":
		sess, verr := d.resolveVerbSession(cs, p.Session)
		if verr != nil {
			return nil, verr
		}
		pty, err := d.resolvePTYForTarget(sess, p.Window)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		switch p.Condition {
		case "window-output":
			return d.prepareOutput(ctx, sess, pty, p.Window, p.Pattern, p.Source, p.New)
		case "window-exit":
			return func() (any, *verbError) { return d.waitWindowExit(sess, pty, p.Window, deadline) }, nil
		default:
			return func() (any, *verbError) { return d.waitWindowIdle(sess, pty, p.Window, p.Idle, deadline) }, nil
		}
	case "agent-state":
		states, verr := parseUntilStates(p.Until)
		if verr != nil {
			return nil, verr
		}
		var watch func(string) bool
		var wait waitFunc
		switch {
		case p.Select != "":
			sel, verr := d.parseVerbSelector(p.Select)
			if verr != nil {
				return nil, verr
			}
			under := strings.TrimSpace(p.Under)
			watch = func(w string) bool { return d.selects(sel, under, w) }
			wait = func() (any, *verbError) {
				return d.waitAgentStateSelect(sel, p.Until, states, p.Every, under, deadline)
			}
		case p.AnySession:
			watch = func(string) bool { return true }
			wait = func() (any, *verbError) { return d.waitAgentStateAnySession(p.Until, states, deadline) }
		default:
			watch = func(w string) bool { return d.waitsIn(cs, p.Session, p.Window, w) }
			wait, verr = d.prepareAgentState(cs, p.Session, p.Window, p.Until, states, deadline)
			if verr != nil {
				return nil, verr
			}
		}
		return func() (any, *verbError) { return d.waitTellsNews(cs, states, watch, wait) }, nil
	case "agent-message":
		return d.prepareAgentMessage(cs, p.Session, p.Window, p.Thread, deadline)
	case waitCommandFinished:
		return d.prepareCommandFinished(cs, p.Session, p.Window, p.CommandSeq, id, deadline)
	case "hold-released":
		name, verr := holdName(p.Name)
		if verr != nil {
			return nil, verr
		}
		return func() (any, *verbError) { return d.waitHoldReleased(name, deadline) }, nil
	case waitPid:
		if p.Pid <= 0 {
			return nil, invalidParam("pid", "Give a process ID above 0.")
		}
		if p.After != "" {
			if _, err := strconv.ParseUint(p.After, 10, 64); err != nil {
				return nil, invalidParam("after", "Give the process start time.")
			}
		}
		return func() (any, *verbError) { return d.waitPidExit(ctx, p.Pid, p.After) }, nil
	case waitFile, waitChanged:
		return d.prepareFileWait(ctx, cs, p)
	default:
		message := "unknown condition " + p.Condition
		if p.Condition == "" {
			message = "condition is required"
		}
		return nil, hintedVerbError(ErrVerbInvalidParams, message, &VerbHint{
			Param:      "condition",
			Accepted:   waitConditions,
			DidYouMean: closestMatch(p.Condition, waitConditions),
		})
	}
}

//go:noinline
func waitMatched(condition string, extra map[string]any) map[string]any {
	res := map[string]any{"type": "wait_result", "condition": condition, "matched": true}
	maps.Copy(res, extra)
	return res
}

func (d *Daemon) waitSessionExists(name string, deadline <-chan struct{}) (any, *verbError) {
	sub := d.events.subscribe(eventFilter{
		session: name,
		types:   map[string]bool{EventSessionCreated: true},
	}, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	if d.manager.GetSession(name) != nil {
		return waitMatched("session-exists", map[string]any{"session": name}), nil
	}
	for {
		select {
		case <-deadline:
			return nil, verbErrParamVerb(ErrVerbTimeout, "timed out waiting for session "+name, "timeout", "list-sessions", "The session was never created within the timeout. Check the name, or raise timeout (milliseconds).")
		case <-sub.ch:
			if d.manager.GetSession(name) != nil {
				return waitMatched("session-exists", map[string]any{"session": name}), nil
			}
		}
	}
}

func (d *Daemon) waitWindowExit(sess *Session, pty *PTY, window string, deadline <-chan struct{}) (any, *verbError) {
	sub := d.events.subscribe(eventFilter{
		session: sess.Name(),
		sess:    sess,
		ptyID:   pty.ID,
		types:   map[string]bool{EventWindowExit: true, EventWindowClosed: true},
	}, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	matched := func() map[string]any {
		pty.awaitExitNote()
		res := waitMatched("window-exit", map[string]any{"window": window})
		exitResult(pty, res)
		return res
	}
	if pty.IsExited() {
		return matched(), nil
	}
	for {
		select {
		case <-deadline:
			return nil, verbErrParam(ErrVerbTimeout, "timed out waiting for window "+window+" to exit", "timeout", "The window's shell was still running when the timeout elapsed. Raise timeout (milliseconds), or send the command that ends it.")
		case <-sub.ch:
			return matched(), nil
		}
	}
}

func (d *Daemon) waitWindowIdle(sess *Session, pty *PTY, window string, idleMs int, deadline <-chan struct{}) (any, *verbError) {
	idle := defaultIdleWindow
	if idleMs > 0 {
		idle = time.Duration(idleMs) * time.Millisecond
	}

	sub := d.events.subscribe(eventFilter{
		session: sess.Name(),
		sess:    sess,
		ptyID:   pty.ID,
		types:   map[string]bool{EventOutput: true},
	}, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	start := quietTick(time.Now())
	reset := func(t *time.Timer, dur time.Duration) {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(dur)
	}
	remaining := func() time.Duration {
		since := max(start, pty.outputTick.Load())
		return idle - time.Duration(quietTick(time.Now())-since)
	}

	timer := time.NewTimer(idle)
	defer timer.Stop()
	for {
		select {
		case <-deadline:
			return nil, verbErrParam(ErrVerbTimeout, "timed out waiting for window "+window+" to go idle", "idle", "The window never stayed quiet for the idle window. Raise timeout, or raise idle if the process outputs in bursts.")
		case <-sub.ch:
			if rem := remaining(); rem <= 0 {
				return waitMatched("window-idle", map[string]any{"window": window, "idle_ms": int(idle / time.Millisecond)}), nil
			} else {
				reset(timer, rem)
			}
		case <-timer.C:
			if rem := remaining(); rem > 0 {
				timer.Reset(rem)
				continue
			}
			return waitMatched("window-idle", map[string]any{"window": window, "idle_ms": int(idle / time.Millisecond)}), nil
		}
	}
}

func (d *Daemon) prepareAgentState(cs *connState, sessionName, window, until string, states map[string]bool, deadline <-chan struct{}) (waitFunc, *verbError) {
	sess, verr := d.resolveVerbSession(cs, sessionName)
	if verr != nil {
		return nil, verr
	}
	targetID := ""
	if window != "" {
		state := sess.GetState()
		idx, err := findWindowStateIndex(state.Windows, window)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		targetID = state.Windows[idx].ID
	}

	return func() (any, *verbError) { return d.waitAgentState(sess, targetID, until, states, deadline) }, nil
}

func (d *Daemon) waitAgentState(sess *Session, targetID, until string, states map[string]bool, deadline <-chan struct{}) (any, *verbError) {
	types := map[string]bool{EventAgentState: true}
	if targetID != "" {
		types[EventWindowClosed] = true
	}
	sub := d.events.subscribe(eventFilter{session: sess.Name(), sess: sess, types: types}, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	closed := func() *verbError {
		return newVerbError(ErrVerbWindowNotFound, "the watched window closed before reaching "+until)
	}
	check := func() (map[string]any, bool) {
		state := sess.GetState()
		for i := range state.Windows {
			w := &state.Windows[i]
			if targetID != "" && w.ID != targetID {
				continue
			}
			if agentReached(w, states) {
				return waitMatched("agent-state", waitAgentData(sess, w)), false
			}
			if targetID != "" {
				return nil, false
			}
		}
		return nil, targetID != ""
	}

	if res, gone := check(); res != nil {
		return res, nil
	} else if gone {
		return nil, closed()
	}
	for {
		select {
		case <-deadline:
			st := sess.GetState()
			var over []*WindowState
			for i := range st.Windows {
				w := &st.Windows[i]
				if (targetID == "" || w.ID == targetID) && states[w.AgentState.Name()] && w.ShownWaitsOn() != "" {
					over = append(over, w)
				}
			}
			return nil, agentStateTimeout(until, over...)
		case ev := <-sub.ch:
			if ev.Type == EventWindowClosed && targetID != "" && ev.Window == targetID {
				return nil, closed()
			}
			if res, gone := check(); res != nil {
				return res, nil
			} else if gone {
				return nil, closed()
			}
		}
	}
}

func waitAgentData(sess *Session, w *WindowState) map[string]any {
	return map[string]any{"session": sess.Name(), "window": w.ID, "name": windowLabelOf(w), "state": w.AgentState.Name()}
}

func agentReached(w *WindowState, states map[string]bool) bool {
	return states[w.AgentState.Name()] && w.ShownWaitsOn() == ""
}

func agentStateTimeout(until string, overJob ...*WindowState) *verbError {
	verr := verbErrParamVerb(ErrVerbTimeout, "timed out waiting for agent state "+until, "until", "get-agent-state", "No agent reached the named state before the timeout. Read the current state, or raise timeout (milliseconds).")
	switch len(overJob) {
	case 0:
		return verr
	case 1:
		verr.Message += ". The agent in window " + shortWindowID(overJob[0].ID) + " waits on " + overJob[0].ShownWaitsOn()
	default:
		verr.Message += ". " + strconv.Itoa(len(overJob)) + " agents wait on a job"
	}
	verr.Hint.Detail = "An agent that waits on a job counts as still at work. Wait again, or look at the pane and stop the job."
	return verr
}

func (d *Daemon) waitAgentStateAnySession(until string, states map[string]bool, deadline <-chan struct{}) (any, *verbError) {
	sub := d.events.subscribe(eventFilter{types: map[string]bool{EventAgentState: true}}, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	check := func() (map[string]any, bool) {
		sessions := d.manager.AllSessions()
		slices.SortFunc(sessions, func(a, b *Session) int { return strings.Compare(a.Name(), b.Name()) })
		for _, sess := range sessions {
			state := sess.GetState()
			for i := range state.Windows {
				w := &state.Windows[i]
				if agentReached(w, states) {
					return waitMatched("agent-state", waitAgentData(sess, w)), true
				}
			}
		}
		return nil, false
	}

	if res, ok := check(); ok {
		return res, nil
	}
	for {
		select {
		case <-deadline:
			var over []*WindowState
			for _, sess := range d.manager.AllSessions() {
				st := sess.GetState()
				for i := range st.Windows {
					w := &st.Windows[i]
					if states[w.AgentState.Name()] && w.ShownWaitsOn() != "" {
						over = append(over, w)
					}
				}
			}
			return nil, agentStateTimeout(until, over...)
		case <-sub.ch:
			if res, ok := check(); ok {
				return res, nil
			}
		}
	}
}

func (d *Daemon) waitAgentStateSelect(sel *Selector, until string, states map[string]bool, every bool, under string, deadline <-chan struct{}) (any, *verbError) {
	sub := d.events.subscribe(eventFilter{types: map[string]bool{
		EventAgentState: true, EventWindowCreated: true, EventWindowClosed: true,
		EventSessionCreated: true, EventSessionClosed: true,
	}}, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	watched := func() []selectedPane {
		panes := d.selectPanes(sel, false)
		if under != "" && len(panes) > 0 {
			links := d.ownTreeLinks()
			panes = sortx.DeleteFunc(panes, func(p selectedPane) bool { return !inOwnTree(links, p.window.ID, under) })
		}
		return panes
	}
	check := func() (map[string]any, bool) {
		panes := watched()
		if every {
			if len(panes) == 0 {
				return nil, false
			}
			matched := make([]map[string]any, 0, len(panes))
			for i := range panes {
				p := &panes[i]
				if !agentReached(&p.window, states) {
					return nil, false
				}
				matched = append(matched, waitAgentData(p.sess, &p.window))
			}
			return waitMatched("agent-state", map[string]any{"select": sel.String(), "every": true, "panes": matched, "total": len(matched)}), true
		}
		for i := range panes {
			p := &panes[i]
			if agentReached(&p.window, states) {
				data := waitAgentData(p.sess, &p.window)
				data["select"] = sel.String()
				return waitMatched("agent-state", data), true
			}
		}
		return nil, false
	}

	if res, ok := check(); ok {
		return res, nil
	}
	for {
		select {
		case <-deadline:
			panes := watched()
			var rest []*WindowState
			for i := range panes {
				w := &panes[i].window
				if states[w.AgentState.Name()] && w.ShownWaitsOn() != "" {
					rest = append(rest, w)
				}
			}
			verr := agentStateTimeout(until, rest...)
			verr.Hint.Command = "tuios list-agents --select '" + sel.String() + "'"
			if len(rest) > 0 {
				return nil, verr
			}
			verr.Hint.Detail = "No pane the selector matches reached the named state before the timeout. list-agents with the same selector shows what it matches and where each pane is now."
			if every {
				verr.Hint.Detail = "Not every pane the selector matches reached the named state before the timeout. list-agents with the same selector shows which have not."
			}
			return nil, verr
		case <-sub.ch:
			if res, ok := check(); ok {
				return res, nil
			}
		}
	}
}

func parseUntilStates(until string) (map[string]bool, *verbError) {
	if strings.TrimSpace(until) == "" {
		return nil, invalidParam("until", "until is required for the agent-state condition")
	}
	states := map[string]bool{}
	for part := range strings.SplitSeq(until, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		st, ok := ParseAgentState(part)
		if !ok {
			return nil, hintedVerbError(ErrVerbInvalidParams, "unknown agent state "+echoName(part), &VerbHint{
				Param:      "until",
				Accepted:   AgentStateNames,
				DidYouMean: closestMatch(part, AgentStateNames),
			})
		}
		states[st.Name()] = true
	}
	return states, nil
}

func (d *Daemon) prepareOutput(ctx context.Context, sess *Session, pty *PTY, window, pattern, source string, fresh bool) (waitFunc, *verbError) {
	if source != "" && source != "visible" && source != "recent" {
		return nil, invalidParam("source", "Use visible or recent.")
	}
	if pattern == "" {
		return nil, invalidParam("pattern", "pattern is required for the window-output condition")
	}
	if fresh && source != "" {
		return nil, invalidParam("new", "new matches the output written after the wait starts, so it takes no source. Drop source")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, verbErrParam(ErrVerbInvalidParams, "invalid pattern: "+err.Error(), "pattern", "pattern is a Go regular expression (RE2 syntax).")
	}
	return func() (any, *verbError) {
		return d.waitWindowOutput(ctx, sess, pty, window, re, source != "visible", fresh)
	}, nil
}

func (d *Daemon) waitWindowOutput(ctx context.Context, sess *Session, pty *PTY, window string, re *regexp.Regexp, scrollback, fresh bool) (any, *verbError) {
	pattern := re.String()
	var checked captureState
	var lastCheck time.Time
	var lastCost time.Duration
	tail := newOutputTail(pattern)
	matches := func() bool {
		var content string
		if scrollback {
			content, checked, lastCost = pty.capturePlainTail(tail)
		} else {
			content, checked, lastCost = pty.capturePlainAt(false)
		}
		lastCheck = time.Now()
		if hook := waitOutputCaptured.Load(); hook != nil {
			(*hook)(lastCost)
		}
		return ctx.Err() != context.Canceled && re.MatchString(content)
	}
	gapLeft := func() time.Duration {
		gap := min(max(waitOutputMinGap, waitOutputCostGaps*lastCost), waitOutputMaxGap)
		return gap - time.Since(lastCheck)
	}
	moved := func() bool { return pty.currentCaptureState() != checked }
	matched := map[string]any{"window": window, "pattern": pattern}

	if fresh {
		tap := pty.addOutputTap()
		defer pty.removeOutputTap(tap)
		var carry []byte
		matches = func() bool {
			carry = append(carry, tap.take()...)
			lastCheck = time.Now()
			text := strings.ReplaceAll(ansi.Strip(string(carry)), "\r\n", "\n")
			if re.MatchString(text) {
				return true
			}
			if cut := len(carry) - newOutputCarry; cut > 0 {
				if i := bytes.IndexByte(carry[cut:], '\n'); i >= 0 {
					cut += i + 1
				}
				carry = append([]byte(nil), carry[cut:]...)
			}
			return false
		}
		moved = tap.pending
		matched["new"] = true
	}

	sub := d.events.subscribe(eventFilter{
		session: sess.Name(),
		sess:    sess,
		ptyID:   pty.ID,
		types:   map[string]bool{EventOutput: true},
	}, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	changed := pty.watchVT()
	if matches() {
		return waitMatched("window-output", matched), nil
	}
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	var pending <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			tail.forget()
			if ctx.Err() == context.DeadlineExceeded && (moved() || !fresh && scrollback && tail.partial) && matches() {
				return waitMatched("window-output", matched), nil
			}
			return nil, verbErrParamVerb(ErrVerbTimeout, "timed out waiting for output matching "+pattern, "pattern", "capture-pane", "No output matched before the timeout. Capture the pane to see what it actually printed, then adjust the pattern or raise timeout.")
		case <-sub.ch:
			if pending != nil {
				continue
			}
		case <-changed:
			changed = nil
		case <-pending:
			pending = nil
		}
		if gap := gapLeft(); gap > 0 {
			if pending == nil {
				timer.Reset(gap)
				pending = timer.C
			}
			continue
		}
		if changed == nil {
			changed = pty.watchVT()
		}
		if ctx.Err() != context.Canceled && moved() && matches() {
			return waitMatched("window-output", matched), nil
		}
	}
}

func (d *Daemon) prepareAgentMessage(cs *connState, sessionName, window string, thread uint64, deadline <-chan struct{}) (waitFunc, *verbError) {
	sess, verr := d.resolveVerbSession(cs, sessionName)
	if verr != nil {
		return nil, verr
	}

	inbox := ""
	if window != "" {
		id, _, err := resolveMailParty(sess.GetState(), window)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		inbox = id
	}

	return func() (any, *verbError) { return d.waitAgentMessage(sess, inbox, thread, deadline) }, nil
}

func (d *Daemon) waitAgentMessage(sess *Session, inbox string, thread uint64, deadline <-chan struct{}) (any, *verbError) {
	baseline := d.agents.highestID()

	thread = d.agents.resolveThread(sess.ID, thread)

	types := map[string]bool{EventAgentMessage: true}
	if inbox != "" {
		types[EventWindowClosed] = true
	}
	sub := d.events.subscribe(eventFilter{session: sess.Name(), sess: sess, types: types}, defaultEventQueue)
	defer d.events.unsubscribe(sub)

	check := func() (AgentMessage, bool) {
		if inbox != "" {
			return d.agents.firstUnread(sess.ID, inbox, thread)
		}
		return d.agents.newerThan(sess.ID, baseline, thread)
	}

	if m, ok := check(); ok {
		return agentMessageMatch(inbox, m), nil
	}
	for {
		select {
		case <-deadline:
			return nil, verbErrParamCmd(ErrVerbTimeout, "timed out waiting for an agent message", "timeout", "tuios read-agent-messages", "Nothing was sent before the timeout. Read the ring to see what is already there, or raise timeout (milliseconds).")
		case ev := <-sub.ch:
			if ev.Type == EventWindowClosed && inbox != "" && ev.Window == inbox {
				return nil, newVerbError(ErrVerbWindowNotFound, "the watched inbox closed before a message arrived")
			}
			if m, ok := check(); ok {
				return agentMessageMatch(inbox, m), nil
			}
		}
	}
}

func agentMessageMatch(inbox string, m AgentMessage) map[string]any {
	return waitMatched("agent-message", map[string]any{
		"window":     inbox,
		"message_id": m.ID,
		"kind":       m.Kind,
		"from":       m.From,
		"from_name":  m.FromLabel,
		"subject":    m.Subject,
		"reply_to":   m.ReplyTo,
		"thread_id":  m.ThreadID,
	})
}

func checkEventTypes(types []string) *verbError {
	for _, t := range types {
		if slices.Contains(knownEventTypes, t) {
			continue
		}
		for ev, hook := range sessionHookEvents {
			if string(hook) == t {
				return invalidParam("types", fmt.Sprintf("%s is a hook name. The event it fires on is %s", echoName(t), ev), knownEventTypes...)
			}
		}
		return invalidParam("types", "unknown event type "+echoName(t), knownEventTypes...)
	}
	return nil
}

func (d *Daemon) endedPaneRefusal(cs *connState, sessionName, window string) *verbError {
	sess, verr := d.resolveVerbSession(cs, sessionName)
	if verr != nil {
		return nil
	}
	pty, err := d.resolvePTYForTarget(sess, window)
	if err != nil {
		return nil
	}
	rp, ok := pty.pty.(*remotePane)
	if !ok {
		return nil
	}
	if why := rp.endedWhy(); why != "" {
		return paneEndedError(&remotePaneEndedError{host: rp.host, why: why})
	}
	return nil
}
