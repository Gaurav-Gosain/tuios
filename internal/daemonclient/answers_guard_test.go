package daemonclient

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"
)

type handshakeDropDaemon struct {
	t         *testing.T
	dropOn    string
	mu        sync.Mutex
	sentVerbs []string
}

func (d *handshakeDropDaemon) Open(context.Context, OpenOptions) (net.Conn, error) {
	client, server := bufferedPair(d.t)
	go d.serve(server)
	return client, nil
}
func (d *handshakeDropDaemon) Status() TransportStatus { return TransportStatus{State: TransportUp} }
func (d *handshakeDropDaemon) Caps() Caps              { return CapHuman }
func (d *handshakeDropDaemon) Close() error            { return nil }

func (d *handshakeDropDaemon) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID   json.RawMessage `json:"id"`
			Verb string          `json:"verb"`
		}
		_ = json.Unmarshal(line, &req)
		d.mu.Lock()
		d.sentVerbs = append(d.sentVerbs, req.Verb)
		drop := req.Verb == d.dropOn
		d.mu.Unlock()
		if drop {
			return
		}
		var res any
		switch req.Verb {
		case "hello":
			res = map[string]any{"protocol": 1, "version": "test", "instance": "run-1"}
		case "attach-presence":
			res = map[string]any{"human_nonce": "n1"}
		default:
			res = map[string]any{"ok": true}
		}
		out, _ := json.Marshal(map[string]any{"id": req.ID, "result": res})
		if _, err := c.Write(append(out, '\n')); err != nil {
			return
		}
	}
}

func TestHelloFailureLeavesRequestUnsent(t *testing.T) {
	d := &handshakeDropDaemon{t: t, dropOn: "hello"}
	r := NewRemote(d, "test")

	_, err := r.Answer("s", "w", PromptAnswer{Action: "approve", PromptID: "p1"})
	if err == nil {
		t.Fatal("expected error when hello drops")
	}
	if VerbReplyLost(err) || !VerbNotSent(err) {
		t.Errorf("Answer failed during hello (verbs sent=%v, respond NEVER sent): VerbNotSent=%v VerbReplyLost=%v err=%v",
			d.sentVerbs, VerbNotSent(err), VerbReplyLost(err), err)
	}

	d2 := &handshakeDropDaemon{t: t, dropOn: "hello"}
	_, err = NewRemote(d2, "test").QueuePrompt(QueuedPrompt{Session: "s", Window: "w", Text: "hi", ID: "c1"})
	if err == nil {
		t.Fatal("expected error when hello drops")
	}
	if VerbReplyLost(err) || !VerbNotSent(err) {
		t.Errorf("QueuePrompt failed during hello (verbs sent=%v, queue-prompt NEVER sent): VerbNotSent=%v VerbReplyLost=%v err=%v",
			d2.sentVerbs, VerbNotSent(err), VerbReplyLost(err), err)
	}
}

func TestPresenceFailureLeavesRequestUnsent(t *testing.T) {
	d := &handshakeDropDaemon{t: t, dropOn: "attach-presence"}
	r := NewRemote(d, "test")

	_, err := r.Answer("s", "w", PromptAnswer{Action: "approve", PromptID: "p1"})
	if err == nil {
		t.Fatal("expected error when attach-presence drops")
	}
	if VerbReplyLost(err) || !VerbNotSent(err) {
		t.Errorf("Answer failed during attach-presence (verbs sent=%v, respond NEVER sent): VerbNotSent=%v AND VerbReplyLost=%v (mutually contradictory!) err=%v",
			d.sentVerbs, VerbNotSent(err), VerbReplyLost(err), err)
	}
}

func TestPresenceRefreshPreservesRetryForUnsentRequest(t *testing.T) {
	calls := 0
	d := &fakeDaemon{
		t:        t,
		instance: "run-1",
		reply: func(_ *fakeDaemon, _ string, p map[string]any) (any, *VerbCallError, bool) {
			calls++
			switch calls {
			case 1:
				return nil, &VerbCallError{Code: ErrVerbNotHuman, Message: "stale nonce"}, false
			case 2:
				return nil, &VerbCallError{Code: ErrVerbUpgradeTryAgain, Message: "upgrading"}, false
			default:
				return map[string]any{"applied": true, "decision": "once"}, nil, false
			}
		},
	}
	err := NewRemote(d, "test").Decide(AttentionItem{RequestID: "r1", Summary: "approve Bash: ls"}, ApprovalReply{Decision: DecideOnce})
	if err != nil {
		t.Errorf("Decide failed after not_human + upgrade_try_again (calls=%d, VerbNotSent=%v): %v", calls, VerbNotSent(err), err)
	}
}

func TestDecideReportsUnappliedDenialMessage(t *testing.T) {
	d := &fakeDaemon{
		t: t,
		reply: func(_ *fakeDaemon, _ string, _ map[string]any) (any, *VerbCallError, bool) {
			return map[string]any{"applied": false, "decision": "deny", "reason": "answered"}, nil, false
		},
	}
	err := NewRemote(d, "test").Decide(AttentionItem{RequestID: "r1", Summary: "approve Bash: rm"}, ApprovalReply{
		Decision: DecideDeny,
		Message:  "do not delete build, run tests first",
	})
	if err == nil {
		t.Errorf("Decide returned nil even though applied=false dropped the person's deny message")
	}
}
