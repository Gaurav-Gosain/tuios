package session

import (
	"encoding/json"
	"testing"
	"time"
)

type silentRig struct {
	t  *testing.T
	d  *Daemon
	sp string
	c  *TUIClient
}

func (r silentRig) verb(name string, params map[string]any) map[string]any {
	r.t.Helper()
	line, err := json.Marshal(map[string]any{"id": 1, "verb": name, "params": params})
	if err != nil {
		r.t.Fatal(err)
	}
	return result(r.t, dialVerb(r.t, r.sp).call(r.t, string(line)))
}

func newSilentRig(t *testing.T) (silentRig, *Session) {
	t.Helper()
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "work")
	c := attachTUI(t, sp, "work")
	c.StartReadLoop()
	return silentRig{t, d, sp, c}, sess
}

// TestAClientThatDoesNotAnswerIsWaitedForOnce: the terminal of an attached
// client is suspended or its machine sleeps, and commands open and change
// panes.
//
// The ways this can fail, written down first:
//   - each command waits for the client again
//   - a pane that opens meanwhile has no place in the layout
//   - the session counts as detached
//   - the client is never asked again after it speaks
func TestAClientThatDoesNotAnswerIsWaitedForOnce(t *testing.T) {
	r, sess := newSilentRig(t)
	r.verb("new-window", map[string]any{"session": "work"})
	if r.d.hasTUIClient(sess) {
		t.Fatal("the client did not answer and still counts as one that does")
	}
	began := time.Now()
	first := sess.GetState().Windows[0].ID
	split := r.verb("split-window", map[string]any{"session": "work", "window": first, "direction": "vertical"})
	r.verb("new-window", map[string]any{"session": "work"})
	r.verb("focus-window", map[string]any{"session": "work", "window": first})
	r.verb("get-window", map[string]any{"session": "work", "window": first})
	if _, err := r.d.routeToTUISync(r.d.findTUIClient(sess.ID), "ask", &RemoteCommandPayload{CommandType: "nothing"}, routedVerbTimeout); err == nil {
		t.Error("setup: the client answered")
	}
	if took := time.Since(began); took > newWindowPlaceWait {
		t.Errorf("five commands took %v with a client that does not answer", took)
	}
	st := sess.GetState()
	if w, ok := findWindowState(st, split["window_id"].(string)); !ok || w.Unplaced || w.Width == 0 {
		t.Errorf("the new half of the split has no place: %+v", w)
	}
	if st.FocusedWindowID != first {
		t.Errorf("the focus is on %q, want %q", st.FocusedWindowID, first)
	}
	if info := r.verb("session-info", map[string]any{"session": "work"}); info["tui_attached"] != true {
		t.Errorf("the session counts as detached: %v", info)
	}
	if err := r.c.NotifyTerminalSize(100, 30); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return r.d.hasTUIClient(sess) }, "the client is asked again after it speaks")
}

// TestAClientThatSpeaksIsNotSilent: a client that sends anything during the
// wait is slow, not silent, and another client that answers is asked in place
// of one that does not.
func TestAClientThatSpeaksIsNotSilent(t *testing.T) {
	r, sess := newSilentRig(t)
	cs, heard := r.d.hearing(sess.ID)
	if err := r.c.NotifyTerminalSize(100, 30); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return cs.heard.Load() > heard }, "the daemon hears the client")
	cs.noteNoAnswer(heard)
	if cs.silent() {
		t.Error("a client that spoke counts as silent")
	}

	cs.noteNoAnswer(cs.heard.Load())
	if got := r.d.answeringClient(sess.ID); got != nil {
		t.Error("a silent client is asked")
	}
	if got := r.d.findTUIClient(sess.ID); got != cs {
		t.Error("a silent client does not count as attached")
	}
	other := attachTUI(t, r.sp, "work")
	other.StartReadLoop()
	cs.noteNoAnswer(cs.heard.Load())
	if got := r.d.answeringClient(sess.ID); got == nil || got == cs {
		t.Error("the client that answers is not asked")
	}
}
