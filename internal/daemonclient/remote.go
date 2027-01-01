package daemonclient

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Remote is an app's view of one machine's daemon over a Transport: its
// calls, its events, its panes, and the person's answers. A call that changes
// something waits for the one before it. A call that only reads waits for no
// other call: it takes a connection that is free, or opens one. So does a call
// that starts an agent, since no other call can name the agent before it ends. Each event
// watch and each pane stream has its own.
type Remote struct {
	t       Transport
	version string

	calls  sync.RWMutex
	order  chan struct{}
	reads  chan struct{}
	starts chan struct{}

	mu    sync.Mutex
	main  *VerbClient
	stale bool
	free  []*VerbClient
	run   string
	hello *DaemonHandshake

	conditionsRun string
	conditions    bool

	hmu   sync.Mutex
	human *VerbClient
	nonce string

	redial chan struct{}
}

// NewRemote returns a Remote that opens its connections on t and announces
// clientVersion in each hello. It opens nothing until the first call.
func NewRemote(t Transport, clientVersion string) *Remote {
	return &Remote{t: t, version: clientVersion, redial: make(chan struct{}, 1), order: make(chan struct{}, 1), reads: make(chan struct{}, readsAtOnce), starts: make(chan struct{}, startsAtOnce)}
}

// Transport returns the transport the Remote opens its connections on.
func (r *Remote) Transport() Transport { return r.t }

// Instance names the run of the daemon that answered the last Call, or is
// empty when it is not known.
func (r *Remote) Instance() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.run
}

// Daemon is what the daemon said about itself when the connection of the last
// Call opened. It is nil before the first Call.
func (r *Remote) Daemon() *DaemonHandshake {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hello
}

const remoteDialTimeout = 20 * time.Second

func (r *Remote) dial(ctx context.Context, human bool) (*VerbClient, error) {
	conn, err := r.t.Open(ctx, OpenOptions{Human: human})
	if err != nil {
		return nil, &verbNotSentError{err}
	}
	vc, err := NewConn(conn, r.version)
	if m, ok := errors.AsType[*ProtocolMismatchError](err); ok && m.DaemonProtocol == 0 && IsConnectionGone(m.Cause) {
		return nil, &verbNotSentError{errfmt.Errorf("%w: %w", ErrNoHello, m.Cause)}
	}
	return vc, err
}

// ErrNoHello says the connection to the daemon ended before the daemon
// answered the hello.
var ErrNoHello = errors.New("the connection closed before tuios answered")

// Call runs one verb on the shared connection and decodes its result into
// out, when out is not nil. A connection that broke is dropped, and the
// call goes again on a new one only when the daemon never got it.
func (r *Remote) Call(verb string, params, out any) error {
	return r.CallAs("", verb, params, out)
}

// CallAs is Call for one run of the daemon. When instance is not empty and
// another run answers, it gives ErrOtherDaemon and sends nothing. The daemon
// compares the if_ parameters when it makes the change, and an older daemon
// refuses the call for them. KnowsConditions tells the two apart.
func (r *Remote) CallAs(instance, verb string, params, out any) error {
	_, err := r.CallRun(instance, verb, params, out)
	return err
}

// CallRun is CallAs that also gives the run of the daemon that answered, for a
// list whose numbers mean nothing in another run.
func (r *Remote) CallRun(instance, verb string, params, out any) (string, error) {
	raw, run, err := r.callRaw(instance, verb, params)
	if err != nil || out == nil {
		return run, err
	}
	return run, jsonx.Unmarshal(raw, out)
}

// KnowsConditions says whether the run instance of the daemon compares the if_
// parameters: if_session_id, if_holder, if_stage_at and if_no_question. The
// daemon tells it once for each run, and one that gives no name for its run is
// older than they are.
func (r *Remote) KnowsConditions(instance string) (bool, error) {
	r.mu.Lock()
	run, knows := r.conditionsRun, r.conditions
	if r.run != run {
		run = ""
	}
	r.mu.Unlock()
	if run != "" && (instance == "" || instance == run) {
		return knows, nil
	}
	var out struct {
		Codes []struct {
			Code string `json:"code"`
		} `json:"error_codes"`
	}
	run, err := r.CallRun(instance, "list-verbs", map[string]any{"verb": "cancel-queued"}, &out)
	if err != nil {
		return false, err
	}
	knows = false
	for _, c := range out.Codes {
		knows = knows || run != "" && c.Code == ErrVerbConditionFailed
	}
	r.mu.Lock()
	r.conditionsRun, r.conditions = run, knows
	r.mu.Unlock()
	return knows, nil
}

func otherRun(instance string, d *DaemonHandshake) error {
	if instance == "" || d != nil && d.Instance == instance {
		return nil
	}
	return ErrOtherDaemon
}

func (r *Remote) callRaw(instance, verb string, params any) (json.RawMessage, string, error) {
	r.calls.RLock()
	defer r.calls.RUnlock()
	turn := r.turn(verb)
	apart := turn != r.order
	turn <- struct{}{}
	defer func() { <-turn }()
	for attempt := 0; ; attempt++ {
		vc, err := r.take(apart)
		if err != nil {
			return nil, "", err
		}
		if err := otherRun(instance, vc.Daemon()); err != nil {
			r.give(vc, apart)
			return nil, "", err
		}
		raw, err := vc.Call(verb, forDaemon(vc.Daemon(), params))
		if err == nil {
			return raw, r.give(vc, apart), nil
		}
		if _, ok := errors.AsType[*VerbCallError](err); ok && !VerbNotSent(err) {
			r.give(vc, apart)
			return nil, "", err
		}
		_ = vc.Close()
		r.lost()
		if attempt > 0 || !VerbNotSent(err) {
			return nil, "", err
		}
	}
}

// CallHuman runs one verb as the person: on the Remote's human connection,
// with the presence's human_nonce added to params. It is for the verbs that
// answer for the person, such as respond and reply-approval. A daemon that
// refuses the nonce with not_human did nothing, so the call goes one more
// time with a fresh presence: the daemon forgets a presence when it restarts
// or when the link that carried it ends.
func (r *Remote) CallHuman(verb string, params map[string]any, out any) error {
	return r.callHuman(verb, params, out, nil)
}

// CallHumanAs is CallHuman for one run of the daemon, as CallAs is Call.
func (r *Remote) CallHumanAs(instance, verb string, params map[string]any, out any) error {
	return r.callHuman(verb, params, out, func(d *DaemonHandshake) error { return otherRun(instance, d) })
}

func (r *Remote) callHuman(verb string, params map[string]any, out any, before func(d *DaemonHandshake) error) error {
	r.hmu.Lock()
	defer r.hmu.Unlock()
	fresh, retried := false, false
	for {
		if r.human == nil {
			if err := r.attachPresenceLocked(); err != nil {
				return err
			}
		}
		p := make(map[string]any, len(params)+1)
		maps.Copy(p, params)
		if verb != "file-list" {
			p["human_nonce"] = r.nonce
		}
		if before != nil {
			if err := before(r.human.Daemon()); err != nil {
				return err
			}
		}
		raw, err := r.human.Call(verb, forDaemon(r.human.Daemon(), p))
		if err == nil {
			if out == nil {
				return nil
			}
			if err := jsonx.Unmarshal(raw, out); err != nil {
				return &verbReplyLostError{err}
			}
			return nil
		}
		if VerbErrCode(err) == ErrVerbNotHuman && !fresh {
			fresh = true
			_ = r.human.Close()
			r.human = nil
			continue
		}
		if _, ok := errors.AsType[*VerbCallError](err); ok && !VerbNotSent(err) {
			return err
		}
		_ = r.human.Close()
		r.human = nil
		if retried || !VerbNotSent(err) {
			return err
		}
		retried = true
	}
}

// ErrNotPerson says the daemon did not take the connection as the person.
var ErrNotPerson = errors.New("the computer did not take this device as the person")

func (r *Remote) attachPresenceLocked() error {
	if !r.t.Caps().Has(CapHuman) {
		return ErrNotPerson
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteDialTimeout)
	vc, err := r.dial(ctx, true)
	cancel()
	if err != nil {
		return err
	}
	raw, err := vc.Call("attach-presence", map[string]any{})
	if err != nil {
		_ = vc.Close()
		if VerbReplyLost(err) || VerbNotSent(err) {
			return &verbNotSentError{err}
		}
		return errfmt.Errorf("%w: %w", ErrNotPerson, err)
	}
	var pr struct {
		Nonce string `json:"human_nonce"`
	}
	if err := jsonx.Unmarshal(raw, &pr); err != nil || pr.Nonce == "" {
		_ = vc.Close()
		return ErrNotPerson
	}
	r.human, r.nonce = vc, pr.Nonce
	return nil
}

// Respond answers the prompt a pane is blocked on, as the person: action is
// approve, deny or text (with value). promptID, when set, refuses a prompt
// that changed since peek-prompt read it. It returns the agent's state after
// the answer.
func (r *Remote) Respond(sess, window, action, value, promptID string) (string, error) {
	res, err := r.Answer(sess, window, PromptAnswer{Action: action, Value: value, PromptID: promptID})
	return res.State, err
}

// PromptAnswer answers a prompt on a pane.
type PromptAnswer struct {
	// Action is one of the prompt's Actions, and Value the option's number
	// for choose or the words for text.
	Action, Value string
	// PromptID is the prompt that was read. The daemon refuses another one
	// with prompt_changed.
	PromptID string
	// Risk are the risk rules the person saw and accepted.
	Risk []string
	// Instance, when set, is the only run of the daemon the answer may go to.
	// Another run gives ErrOtherDaemon, and nothing is sent.
	Instance string
}

// PromptResult is what came of an answer.
type PromptResult struct {
	Sent string `json:"sent"`
	// SettledBy is state, prompt or gone when the prompt went away, and
	// timeout when it is still on the screen.
	SettledBy string `json:"settled_by"`
	State     string `json:"state"`
}

// Stuck reports that the prompt was still on the screen after the answer.
func (p PromptResult) Stuck() bool { return p.SettledBy == "timeout" }

// Answer answers the prompt a pane is blocked on, as the person.
func (r *Remote) Answer(sess, window string, a PromptAnswer) (PromptResult, error) {
	params := map[string]any{"session": sess, "window": window, "action": a.Action}
	if a.Value != "" {
		params["value"] = a.Value
	}
	if a.PromptID != "" {
		params["prompt_id"] = a.PromptID
	}
	if len(a.Risk) > 0 {
		params["risk_ack"] = a.Risk
	}
	var res PromptResult
	err := r.CallHumanAs(a.Instance, "respond", params, &res)
	return res, err
}

// ErrOtherDaemon says that the daemon is not the run that a call is for: it
// started again since then.
var ErrOtherDaemon = errors.New("the daemon started again")

// QueuedPrompt is a message for an agent's queue. The daemon takes a second
// message of the same ID as the first one, while the same run of the daemon
// lasts.
type QueuedPrompt struct {
	Images                [][]byte
	Session, Window, Text string
	// ID is the client's own name for the message.
	ID string
	// Instance, when set, is the only run of the daemon the message may go
	// to. Another run gives ErrOtherDaemon, and nothing is sent.
	Instance string
	// Sending runs right before each send with the run of the daemon that
	// gets the message. An error stops the send.
	Sending func(instance string) error
	// Expect names the agent that the message is for.
	Expect Expect
}

// QueuePrompt queues a message as the person and returns the entry's id.
func (r *Remote) QueuePrompt(q QueuedPrompt) (string, error) {
	params := map[string]any{"session": q.Session, "window": q.Window, "text": q.Text}
	if len(q.Images) != 0 {
		delete(params, "text")
		var parts []map[string]any
		if q.Text != "" {
			parts = append(parts, map[string]any{"kind": "text", "text": q.Text})
		}
		for i, data := range q.Images {
			parts = append(parts, map[string]any{"kind": "image", "data": data, "n": i + 1})
		}
		params["parts"] = parts
	}
	if q.ID != "" {
		params["client_id"] = q.ID
	}
	params = q.Expect.On(params)
	var out struct {
		ID string `json:"id"`
	}
	err := r.callHuman("queue-prompt", params, &out, func(d *DaemonHandshake) error {
		if err := otherRun(q.Instance, d); err != nil || q.Sending == nil {
			return err
		}
		if d == nil {
			return q.Sending("")
		}
		return q.Sending(d.Instance)
	})
	return out.ID, err
}

// Event is one event of the daemon's stream, as much of it as an app reads.
// Raw holds the whole line.
type Event struct {
	Seq       uint64         `json:"seq"`
	Type      string         `json:"type"`
	Session   string         `json:"session"`
	Window    string         `json:"window"`
	Title     string         `json:"title"`
	Body      string         `json:"body"`
	State     string         `json:"state"`
	Action    string         `json:"action"`
	Reason    string         `json:"reason"`
	Host      string         `json:"host"`
	Status    string         `json:"status"`
	Time      int64          `json:"time"`
	Attention *AttentionItem `json:"attention"`

	Raw json.RawMessage `json:"-"`
}

// Watch status events. Watch calls fn with these Types besides the
// daemon's own events.
const (
	// WatchUp: the subscription is open. Events from before it may be
	// missing, so read the lists again.
	WatchUp = "watch-up"
	// WatchDown: the connection broke. State holds the error. Watch dials
	// again.
	WatchDown = "watch-down"
)

// Redial makes a Watch that waits to dial again dial now. An app calls it when
// its link is up again.
func (r *Remote) Redial() {
	select {
	case r.redial <- struct{}{}:
	default:
	}
}

// Watch follows the daemon's events of the given types until ctx ends,
// dialing again after a lost connection, with a wait that grows to 15 s
// (Redial ends the wait). It calls fn on its own goroutine.
func (r *Remote) Watch(ctx context.Context, types []string, fn func(Event)) {
	wait := time.Second
	for ctx.Err() == nil {
		up, err := r.watchOnce(ctx, types, fn)
		if ctx.Err() != nil {
			return
		}
		if up {
			wait = time.Second
		}
		msg := "the connection closed"
		if err != nil {
			msg = err.Error()
		}
		fn(Event{Type: WatchDown, State: msg})
		select {
		case <-ctx.Done():
			return
		case <-r.redial:
			wait = time.Second
		case <-time.After(wait):
			wait = min(wait*2, 15*time.Second)
		}
	}
}

func (r *Remote) watchOnce(ctx context.Context, types []string, fn func(Event)) (bool, error) {
	dctx, cancel := context.WithTimeout(ctx, remoteDialTimeout)
	vc, err := r.dial(dctx, false)
	cancel()
	if err != nil {
		return false, err
	}
	defer vc.Close()
	stop := context.AfterFunc(ctx, func() { _ = vc.Close() })
	defer stop()
	if err := subscribe(vc, types); err != nil {
		return false, err
	}
	fn(Event{Type: WatchUp})
	for {
		line, err := vc.ReadEventLine(0)
		if err != nil {
			return true, err
		}
		var ev Event
		if jsonx.Unmarshal(line, &ev) != nil || ev.Type == "" || ev.Type == EventSubscribed {
			continue
		}
		ev.Raw = append(json.RawMessage(nil), line...)
		fn(ev)
	}
}

func subscribe(vc *VerbClient, types []string) error {
	for {
		_, err := vc.Call("subscribe", SubscribeParams(vc.Daemon(), types))
		ve, ok := errors.AsType[*VerbCallError](err)
		if !ok || ve.Code != "invalid_params" || ve.Hint == nil || len(ve.Hint.Accepted) == 0 {
			return err
		}
		known := slices.DeleteFunc(slices.Clone(types), func(t string) bool { return !slices.Contains(ve.Hint.Accepted, t) })
		if len(known) == 0 || len(known) == len(types) {
			return err
		}
		types = known
	}
}

// OpenPane opens a stream of one pane on a connection of the person's: its
// screen as it is, then its output. params are stream-pane's.
func (r *Remote) OpenPane(ctx context.Context, params map[string]any) (*PaneStream, PaneStreamReply, error) {
	human := r.t.Caps().Has(CapHuman)
	dctx, cancel := context.WithTimeout(ctx, remoteDialTimeout)
	vc, err := r.dial(dctx, human)
	cancel()
	if err != nil {
		return nil, PaneStreamReply{}, err
	}
	ps, reply, err := vc.OpenPaneStream(params)
	if err != nil {
		_ = vc.Close()
	}
	return ps, reply, err
}

// Close ends the Remote's connections and its transport.
func (r *Remote) Close() error {
	r.calls.Lock()
	r.lost()
	r.dropStale()
	r.calls.Unlock()
	r.hmu.Lock()
	if r.human != nil {
		_ = r.human.Close()
		r.human = nil
	}
	r.hmu.Unlock()
	return r.t.Close()
}

// SessionRow is one session as list-sessions gives it.
type SessionRow struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Dir is the name of the folder, for a label. It is no path.
	Dir string `json:"dir"`
	// Cwd is the folder. An older daemon does not send it.
	Cwd        string `json:"cwd"`
	LastActive int64  `json:"last_active"`
}

// Folder is the path of the folder of the session, or nothing when the daemon
// did not send a path.
func (s SessionRow) Folder() string {
	for _, p := range []string{s.Cwd, s.Dir} {
		if WholePath(p) {
			return p
		}
	}
	return ""
}

// WholePath says if p names a place from the root of a machine. The machine can
// have another system than this one.
func WholePath(p string) bool {
	return strings.HasPrefix(p, "/") || len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// Sessions lists the daemon's sessions.
func (r *Remote) Sessions() ([]SessionRow, error) {
	var out struct {
		Sessions []SessionRow `json:"sessions"`
	}
	err := r.Call("list-sessions", nil, &out)
	return out.Sessions, err
}

// Windows lists the windows of one session.
func (r *Remote) Windows(sess string) ([]WindowRow, error) {
	var out struct {
		Windows []WindowRow `json:"windows"`
	}
	err := r.Call("list-windows", map[string]any{"session": sess}, &out)
	return out.Windows, err
}

// Attention lists the open Inbox items.
func (r *Remote) Attention() ([]AttentionItem, error) {
	var out struct {
		Items []AttentionItem `json:"items"`
	}
	err := r.Call("list-attention", nil, &out)
	return out.Items, err
}
