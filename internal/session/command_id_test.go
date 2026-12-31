package session

import (
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"tuios.dev/vt"
)

const receiptPrompt = "\x1b]133;A\x07$ \x1b]133;B\x07"
const receiptC = "\r\n\x1b]133;C\x07"
const receiptD = "\r\n\x1b]133;D"
const receiptPair = receiptPrompt + "repeat" + receiptC + "first" + receiptD + ";7\x07" + receiptPrompt + "repeat" + receiptC + "second" + receiptD + ";0\x07"

type receiptIO struct {
	paneIO
	input strings.Builder
	enter func()
}

func (x *receiptIO) Write(b []byte) (int, error) {
	n, err := x.input.Write(b)
	if string(b) == "\r" && x.enter != nil {
		x.enter()
	}
	return n, err
}

type receiptRig struct {
	d  *Daemon
	s  *Session
	p  *PTY
	io *receiptIO
}

func newReceiptRig(t *testing.T) *receiptRig {
	t.Helper()
	m := NewManager()
	d := &Daemon{ctx: t.Context(), manager: m, events: newEventHub()}
	term := vt.NewWithScrollback(64, 10, 100)
	x := &receiptIO{}
	p := &PTY{ID: "pty-X", windowID: "win-A", ctx: t.Context(), pty: x, terminal: term, marks: term.SemanticMarkers()}
	s := &Session{ID: "id-S", ptys: map[string]*PTY{p.ID: p}, state: &SessionState{Windows: []WindowState{{ID: p.windowID, PTYID: p.ID}}, FocusedWindowID: p.windowID}, cwdCache: map[string]string{}, cwdReadAt: time.Now()}
	s.setName("work")
	m.sessions[s.Name()], m.byID[s.ID] = s, s
	term.SetCallbacks(vt.Callbacks{SemanticMark: p.noteShellMark})
	p.emit = func(e SessionEvent) {
		d.events.publish(streamEvent{Type: e.Type, Session: s.Name(), Window: p.windowID, PTYID: p.ID, Cmdline: e.Cmdline, CommandSeq: e.CommandSeq, ExitCode: e.ExitCode, DurationMS: e.DurationMS})
	}
	t.Cleanup(func() { d.wg.Wait() })
	return &receiptRig{d, s, p, x}
}

func (r *receiptRig) feed(t *testing.T, data string) {
	t.Helper()
	r.p.terminalMu.Lock()
	defer r.p.terminalMu.Unlock()
	if _, err := r.p.terminal.Write([]byte(data)); err != nil {
		t.Fatal(err)
	}
}

func (r *receiptRig) wait(raw string) (any, *verbError) {
	return r.d.verbWaitFor(&connState{}, []byte(raw))
}

func (r *receiptRig) run(t *testing.T) (any, *verbError) {
	t.Helper()
	before := foregroundPGID
	defer func() { foregroundPGID = before }()
	foregroundPGID = func(pid int) (int, bool) { return pid, true }
	r.p.proc = &os.Process{Pid: 100000001}
	return r.d.verbRun(nil, []byte(`{"session":"work","window":"win-A","command":"repeat","timeout":900}`))
}

const waitReceipt = `{"session":"work","window":"win-A","condition":"command-finished","command_id":"pty-X:1","timeout":200}`

func TestCommandIDBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newReceiptRig(t)
		r.feed(t, receiptPrompt+"busy"+receiptC)
		w := map[string]any{"pty_id": r.p.ID}
		addShellFacts(r.s, map[string]any{"windows": []map[string]any{w}})
		if w["command_id"] != "pty-X:1" || w["command_running"] != true {
			t.Errorf("window = %v", w)
		}
		if v, e := r.run(t); v != nil || e == nil || e.Code != ErrVerbNotAtPrompt || r.io.input.Len() != 0 {
			t.Fatalf("reply=%v err=%v input=%q", v, e, r.io.input.String())
		}
		done := make(chan struct{})
		go func() { defer close(done); time.Sleep(10 * time.Millisecond); r.feed(t, receiptD+";7\x07") }()
		defer func() { <-done }()
		for range 2 {
			v, e := r.wait(waitReceipt)
			if e != nil || v.(map[string]any)["exit_code"] != 7 || v.(map[string]any)["command_id"] != "pty-X:1" {
				t.Fatalf("reply=%v err=%v", v, e)
			}
		}
		r.feed(t, receiptPrompt+receiptC)
		if v, e := r.wait(waitReceipt); v != nil || e == nil || e.Code != ErrVerbConditionFailed {
			t.Fatalf("expired at start: reply=%v err=%v", v, e)
		}
	})
}

func TestCommandIDBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newReceiptRig(t)
		r.feed(t, receiptPrompt)
		r.io.enter = func() { r.feed(t, strings.TrimPrefix(receiptPair, receiptPrompt)) }
		if v, e := r.run(t); v != nil || e == nil || e.Code != ErrVerbConditionFailed {
			t.Errorf("mixed results: reply=%v err=%v", v, e)
		}
		for _, id := range []string{"pty-X:1", "pty-X:3", "other:2"} {
			v, e := r.wait(strings.Replace(waitReceipt, "pty-X:1", id, 1))
			if v != nil || e == nil || e.Code != ErrVerbConditionFailed {
				t.Errorf("%s: reply=%v err=%v", id, v, e)
			}
		}
		v, e := r.wait(strings.Replace(waitReceipt, `"command_id":"pty-X:1"`, `"command_seq":0`, 1))
		if e != nil || v.(map[string]any)["command_seq"] != uint64(2) {
			t.Fatalf("threshold: reply=%v err=%v", v, e)
		}
	})
}

func TestCommandIDReconnect(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	openFakeShell(t, c, "build")
	res := result(t, callP(c, t, "run", map[string]any{"session": "work", "window": "build", "command": "exit 7", "timeout": 3000}))
	id, _ := res["command_id"].(string)
	if id == "" {
		t.Fatalf("no command ID in %v", res)
	}
	_ = c.conn.Close()
	other := dialVerb(t, sp)
	params := map[string]any{"session": "work", "window": "build", "condition": "command-finished", "command_id": id, "timeout": 500}
	got := result(t, callP(other, t, "wait-for", params))
	if got["command_id"] != id || got["exit_code"] != float64(7) {
		t.Fatal(got)
	}
	params["command_seq"] = 0
	mustRefuse(t, callP(other, t, "wait-for", params), ErrVerbInvalidParams, "both selectors")
}

func TestCommandIDTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newReceiptRig(t)
		r.feed(t, receiptPrompt)
		r.io.enter = func() { r.feed(t, "repeat"+receiptC) }
		if v, e := r.run(t); v != nil || e == nil || e.Code != ErrVerbTimeout || e.Hint == nil || !strings.Contains(e.Hint.Command, "--command-id pty-X:1") {
			t.Fatalf("timeout: reply=%v err=%#v", v, e)
		}
		r.feed(t, "answer"+receiptD+"\x07"+receiptPrompt)
		got, e := r.wait(waitReceipt)
		if e != nil || got.(map[string]any)["exit_code"] != nil {
			t.Fatalf("unknown status: reply=%v err=%v", got, e)
		}
		r.io.enter = func() { r.feed(t, "repeat"+receiptC+"unmarked\r\n"+receiptPrompt) }
		got, e = r.run(t)
		if e != nil || got.(map[string]any)["output"] != "" || got.(map[string]any)["truncated"] != true {
			t.Fatalf("implicit finish: reply=%v err=%v", got, e)
		}
	})
}

func TestCommandIDScope(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newReceiptRig(t)
		r.feed(t, receiptPrompt+receiptC+receiptD+";0\x07")
		child := strings.Replace(waitReceipt, `,"timeout":200`, "", 1)
		got, err := r.wait(`{"condition":"any","conditions":[{"condition":"session-exists","session":"missing"},` + child + `]}`)
		if err != nil || got.(map[string]any)["index"] != 1 || got.(map[string]any)["command_id"] != "pty-X:1" {
			t.Fatalf("any: reply=%v err=%v", got, err)
		}
		for _, bad := range []string{
			strings.Replace(child, `"pty-X:1"`, `""`, 1),
			strings.Replace(child, `"pty-X:1"`, `null`, 1),
			strings.Replace(child, `"window":"win-A",`, "", 1),
			strings.Replace(child, "command-finished", "window-exit", 1),
		} {
			if v, e := r.wait(bad); v != nil || e == nil || e.Code != ErrVerbInvalidParams {
				t.Errorf("invalid %s: reply=%v err=%v", bad, v, e)
			}
		}
		r.feed(t, receiptPrompt+"next"+receiptC)
		time.AfterFunc(time.Millisecond, func() { r.p.emit(SessionEvent{Type: EventWindowClosed}) })
		v, e := r.wait(strings.Replace(waitReceipt, "pty-X:1", "pty-X:2", 1))
		if v != nil || e == nil || e.Code != ErrVerbPTYNotFound {
			t.Fatalf("closed: reply=%v err=%v", v, e)
		}
	})
}
