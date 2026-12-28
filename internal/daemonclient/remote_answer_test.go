package daemonclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
)

type fakeDaemon struct {
	t        *testing.T
	mu       sync.Mutex
	instance string
	nonces   int
	calls    []map[string]any
	reply    func(d *fakeDaemon, verb string, p map[string]any) (any, *VerbCallError, bool)
}

func (d *fakeDaemon) Open(context.Context, OpenOptions) (net.Conn, error) {
	client, server := bufferedPair(d.t)
	go d.serve(server)
	return client, nil
}
func (d *fakeDaemon) Status() TransportStatus { return TransportStatus{State: TransportUp} }
func (d *fakeDaemon) Caps() Caps              { return CapHuman }
func (d *fakeDaemon) Close() error            { return nil }

func (d *fakeDaemon) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Verb   string          `json:"verb"`
			Params map[string]any  `json:"params"`
		}
		_ = json.Unmarshal(line, &req)
		d.mu.Lock()
		var res any
		var fault *VerbCallError
		lost := false
		switch req.Verb {
		case "hello":
			res = map[string]any{"protocol": 1, "version": "test", "instance": d.instance}
		case "attach-presence":
			d.nonces++
			res = map[string]any{"human_nonce": fmt.Sprint("n", d.nonces)}
		default:
			d.calls = append(d.calls, req.Params)
			res, fault, lost = d.reply(d, req.Verb, req.Params)
		}
		d.mu.Unlock()
		if lost {
			return
		}
		out := map[string]any{"id": req.ID, "result": res}
		if fault != nil {
			out = map[string]any{"id": req.ID, "error": map[string]any{"code": fault.Code, "message": fault.Message, "hint": fault.Hint}}
		}
		data, _ := json.Marshal(out)
		if _, err := c.Write(append(data, '\n')); err != nil {
			return
		}
	}
}

func (d *fakeDaemon) sent() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.calls)
}

// TestNotHumanGetsOneFreshPresence: a daemon that forgot the presence gets the
// answer once more with a new one, and never a third time.
func TestNotHumanGetsOneFreshPresence(t *testing.T) {
	forgot := &VerbCallError{Code: ErrVerbNotHuman, Message: "no"}
	d := &fakeDaemon{t: t, reply: func(_ *fakeDaemon, _ string, p map[string]any) (any, *VerbCallError, bool) {
		if p["human_nonce"] == "n1" {
			return nil, forgot, false
		}
		return map[string]any{"applied": true, "decision": "once"}, nil, false
	}}
	it := AttentionItem{RequestID: "r1", Summary: "approve Bash: ls"}
	if err := NewRemote(d, "test").Decide(it, ApprovalReply{Decision: DecideOnce}); err != nil {
		t.Fatalf("the second presence does not answer: %v", err)
	}
	if n := d.sent(); n != 2 {
		t.Fatalf("%d sends, want 2", n)
	}
	d = &fakeDaemon{t: t, reply: func(*fakeDaemon, string, map[string]any) (any, *VerbCallError, bool) { return nil, forgot, false }}
	err := NewRemote(d, "test").Decide(it, ApprovalReply{Decision: DecideOnce})
	if VerbErrCode(err) != ErrVerbNotHuman || d.sent() != 2 {
		t.Fatalf("a daemon that always refuses got %d sends and gave %v", d.sent(), err)
	}
}

// TestALostReplyIsNotSentAgain: the daemon may have run an answer whose reply
// is lost, so the client reports it and sends nothing more.
func TestALostReplyIsNotSentAgain(t *testing.T) {
	d := &fakeDaemon{t: t, reply: func(*fakeDaemon, string, map[string]any) (any, *VerbCallError, bool) { return nil, nil, true }}
	_, err := NewRemote(d, "test").Answer("s", "w", PromptAnswer{Action: "approve", PromptID: "p"})
	if !VerbReplyLost(err) || VerbNotSent(err) || d.sent() != 1 {
		t.Fatalf("%d sends and %v", d.sent(), err)
	}
}

// TestAnotherDaemonRunGetsNoUnsureMessage: a message bound to one run of the
// daemon does not go to the next one, which cannot know it.
func TestAnotherDaemonRunGetsNoUnsureMessage(t *testing.T) {
	d := &fakeDaemon{t: t, instance: "second", reply: func(*fakeDaemon, string, map[string]any) (any, *VerbCallError, bool) {
		return map[string]any{"id": "q1"}, nil, false
	}}
	r := NewRemote(d, "test")
	if _, err := r.QueuePrompt(QueuedPrompt{Session: "s", Window: "w", Text: "x", ID: "c1", Instance: "first"}); !errors.Is(err, ErrOtherDaemon) || d.sent() != 0 {
		t.Fatalf("%d sends and %v", d.sent(), err)
	}
	stop := errors.New("not kept")
	if _, err := r.QueuePrompt(QueuedPrompt{Text: "x", Sending: func(string) error { return stop }}); !errors.Is(err, stop) || d.sent() != 0 {
		t.Fatalf("a message that the device did not keep went out: %d sends and %v", d.sent(), err)
	}
	saw := ""
	id, err := r.QueuePrompt(QueuedPrompt{Session: "s", Window: "w", Text: "x", ID: "c1", Instance: "second", Sending: func(i string) error { saw = i; return nil }})
	if id != "q1" || err != nil || saw != "second" || d.calls[0]["client_id"] != "c1" {
		t.Fatalf("id %q, run %q, sent %v: %v", id, saw, d.calls, err)
	}
}

// TestAConditionIsNeverDropped: an older daemon refuses the call for its
// condition, and it does not get the call without it.
func TestAConditionIsNeverDropped(t *testing.T) {
	params := map[string]any{"session": "s", "if_session_id": "s1", "if_no_question": true}
	for code, hint := range map[string]*VerbHint{
		"invalid_params":       {Param: "if_session_id", Accepted: []string{"session"}},
		ErrVerbConditionFailed: {Param: "if_session_id"},
	} {
		for _, call := range []func(*Remote) error{
			func(r *Remote) error { return r.CallAs("", "kill-session", params, nil) },
			func(r *Remote) error { return r.CallHumanAs("", "cancel-queued", params, nil) },
		} {
			d := &fakeDaemon{t: t, reply: func(*fakeDaemon, string, map[string]any) (any, *VerbCallError, bool) {
				return nil, &VerbCallError{Code: code, Message: "no", Hint: hint}, false
			}}
			if err := call(NewRemote(d, "test")); VerbErrCode(err) != code || d.sent() != 1 || d.calls[0]["if_session_id"] != "s1" {
				t.Errorf("%s: the daemon got %v and gave %v", code, d.calls, err)
			}
		}
	}
}

// TestOneLookForEachRun: the app asks each run of the daemon once if it compares
// conditions. A run without the error code, or without a name, does not.
func TestOneLookForEachRun(t *testing.T) {
	codes := []map[string]any{{"code": "invalid_params"}, {"code": ErrVerbConditionFailed}, {"code": "timeout"}}
	d := &fakeDaemon{t: t, instance: "one", reply: func(d *fakeDaemon, verb string, _ map[string]any) (any, *VerbCallError, bool) {
		if verb == "leave" {
			return nil, nil, true
		}
		return map[string]any{"error_codes": codes}, nil, false
	}}
	r := NewRemote(d, "test")
	look := func(run string, want bool, sent int) {
		t.Helper()
		if got, err := r.KnowsConditions(run); got != want || err != nil || d.sent() != sent {
			t.Errorf("run %q: %v, %v after %d calls, want %v after %d", run, got, err, d.sent(), want, sent)
		}
	}
	next := func(run string, now ...map[string]any) {
		d.mu.Lock()
		d.instance, codes = run, now
		d.mu.Unlock()
		_ = r.Call("leave", nil, nil)
	}
	look("one", true, 1)
	look("one", true, 1)
	look("", true, 1)
	if _, err := r.KnowsConditions("two"); !errors.Is(err, ErrOtherDaemon) || d.sent() != 1 {
		t.Errorf("another run: %v after %d calls", err, d.sent())
	}
	next("older", map[string]any{"code": "invalid_params"})
	look("older", false, 3)
	look("older", false, 3)
	next("", map[string]any{"code": ErrVerbConditionFailed})
	look("", false, 5)
}

// TestAListNamesItsRun: a list says which run of the daemon gave it.
func TestAListNamesItsRun(t *testing.T) {
	d := &fakeDaemon{t: t, instance: "second", reply: func(*fakeDaemon, string, map[string]any) (any, *VerbCallError, bool) {
		return map[string]any{}, nil, false
	}}
	r := NewRemote(d, "test")
	if run, err := r.CallRun("", "list-queued", nil, nil); run != "second" || err != nil {
		t.Fatalf("run %q and %v", run, err)
	}
	if _, err := r.CallRun("first", "list-queued", nil, nil); !errors.Is(err, ErrOtherDaemon) || d.sent() != 1 {
		t.Fatalf("%d sends and %v", d.sent(), err)
	}
}

// TestTheFirstAnswerStands: an answer that comes second is reported as such,
// the same answer twice is no error, and a changed request is named.
func TestTheFirstAnswerStands(t *testing.T) {
	for name, tc := range map[string]struct {
		res  map[string]any
		want func(err error) bool
	}{
		"applied":        {map[string]any{"applied": true, "decision": "once"}, func(err error) bool { return err == nil }},
		"same again":     {map[string]any{"applied": false, "decision": "once"}, func(err error) bool { return err == nil }},
		"another answer": {map[string]any{"applied": false, "decision": "deny"}, func(err error) bool { e, ok := errors.AsType[*AnsweredError](err); return ok && e.Answer == "deny" }},
		"changed":        {map[string]any{"applied": false, "reason": "changed"}, func(err error) bool { return errors.Is(err, ErrAnswerChanged) }},
	} {
		d := &fakeDaemon{t: t, reply: func(*fakeDaemon, string, map[string]any) (any, *VerbCallError, bool) { return tc.res, nil, false }}
		if err := NewRemote(d, "test").Decide(AttentionItem{RequestID: "r"}, ApprovalReply{Decision: DecideOnce}); !tc.want(err) {
			t.Errorf("%s gives %v", name, err)
		}
	}
}

func TestQueuePictureOrder(t *testing.T) {
	d := &fakeDaemon{t: t, reply: func(*fakeDaemon, string, map[string]any) (any, *VerbCallError, bool) {
		return map[string]any{"id": "q1"}, nil, false
	}}
	_, err := NewRemote(d, "test").QueuePrompt(QueuedPrompt{ID: "c1", Text: " caption ", Images: [][]byte{{1}, {2}}})
	if err != nil {
		t.Fatal(err)
	}
	p := d.calls[0]
	parts, _ := json.Marshal(p["parts"])
	if p["text"] != nil || p["client_id"] != "c1" || string(parts) != `[{"kind":"text","text":" caption "},{"data":"AQ==","kind":"image","n":1},{"data":"Ag==","kind":"image","n":2}]` {
		t.Fatal(p)
	}
}

// TestACallForOneRunOfTheDaemon: a call that names a run of the daemon goes to
// no other run, on the shared connection and on the one of the person.
func TestACallForOneRunOfTheDaemon(t *testing.T) {
	d := &fakeDaemon{t: t, instance: "second", reply: func(*fakeDaemon, string, map[string]any) (any, *VerbCallError, bool) {
		return map[string]any{}, nil, false
	}}
	r := NewRemote(d, "test")
	params := map[string]any{"session": "s"}
	for name, call := range map[string]func(run string) error{
		"shared": func(run string) error { return r.CallAs(run, "kill-session", params, nil) },
		"person": func(run string) error { return r.CallHumanAs(run, "cancel-queued", params, nil) },
	} {
		before := d.sent()
		if err := call("first"); !errors.Is(err, ErrOtherDaemon) || d.sent() != before {
			t.Errorf("%s: %d sends and %v", name, d.sent()-before, err)
		}
		if err := call("second"); err != nil || d.sent() != before+1 {
			t.Errorf("%s: %d sends and %v", name, d.sent()-before, err)
		}
	}
}
