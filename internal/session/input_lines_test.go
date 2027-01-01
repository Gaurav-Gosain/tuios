package session

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type inputRig struct {
	d    *Daemon
	sock string
	c    *TUIClient
	sess *Session
	pty  [2]*PTY
	file [2]string
}

func newInputRig(t *testing.T) *inputRig {
	t.Helper()
	d, sp := startTestDaemon(t)
	r := &inputRig{d: d, sock: sp, sess: makeSessionWithWindow(t, d, "work")}
	if _, err := r.sess.AddDaemonWindow("b", nil); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for i, w := range r.sess.GetState().Windows {
		r.pty[i], r.file[i] = r.sess.GetPTY(w.PTYID), filepath.Join(dir, fmt.Sprint(i))
		if _, err := r.pty[i].Write([]byte("stty raw -echo; exec cat > '" + r.file[i] + "'\r")); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, func() bool { _, err := os.Stat(r.file[i]); return err == nil }, "the program in the pane reads")
	}
	r.c = attachTUI(t, sp, "work")
	r.c.StartReadLoop()
	return r
}

func (r *inputRig) hold(pane int) (release func()) {
	r.pty[pane].inputMu.Lock()
	return sync.OnceFunc(r.pty[pane].inputMu.Unlock)
}

func (r *inputRig) send(t *testing.T, pane int, text string) {
	t.Helper()
	if err := r.c.WritePTY(r.pty[pane].ID, []byte(text)); err != nil {
		t.Fatal(err)
	}
}

func (r *inputRig) got(pane int) string {
	data, _ := os.ReadFile(r.file[pane])
	return string(data)
}

func (r *inputRig) wants(t *testing.T, pane int, want string) {
	t.Helper()
	waitUntil(t, func() bool { return len(r.got(pane)) >= len(want) }, "the pane has its input")
	if got := r.got(pane); got != want {
		t.Errorf("pane %d got %d bytes, want %d in order", pane, len(got), len(want))
	}
}

func numberedLines(from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, "%06d ", i)
	}
	return b.String()
}

// TestAPaneThatDoesNotReadHoldsNoOtherPane: a client types into a pane that
// takes no input, and then into another one.
//
// The ways this can fail, written down first:
//   - the other pane, or another request, waits for the first pane
//   - the input of the first pane comes in another order, or a part is lost
//   - keys pass a paste before them
//   - the client hears that its paste is in before it is
//   - the input is lost when the client leaves or goes to another session
//   - the client that left stays on the list, and its size holds the session
//   - a prompt that the daemon types into one pane holds the keys of all
func TestAPaneThatDoesNotReadHoldsNoOtherPane(t *testing.T) {
	t.Run("order", func(t *testing.T) {
		r := newInputRig(t)
		release := r.hold(0)
		defer release()
		want := ""
		for i := range 300 {
			r.send(t, 0, numberedLines(i, i+1))
			want += numberedLines(i, i+1)
		}
		paste := numberedLines(300, 300+2*largeFrame/7)
		r.send(t, 0, paste)
		r.send(t, 0, "after")
		want += paste + "after"
		began := time.Now()
		r.send(t, 1, "key")
		r.wants(t, 1, "key")
		if _, err := r.c.GetTerminalState(r.pty[1].ID, 0, 0); err != nil {
			t.Error(err)
		}
		r.send(t, 1, " and another")
		r.wants(t, 1, "key and another")
		t.Logf("the other pane had its key after %v", time.Since(began))
		r.c.mu.Lock()
		held := r.c.inputHolds[r.pty[0].ID] != nil
		r.c.mu.Unlock()
		if !held || r.got(0) != "" {
			t.Errorf("the client thinks the paste is in: %v, the pane has %d bytes", !held, len(r.got(0)))
		}
		release()
		r.wants(t, 0, want)
	})
	t.Run("the client leaves", func(t *testing.T) {
		r := newInputRig(t)
		release := r.hold(0)
		defer release()
		r.send(t, 0, numberedLines(0, 1))
		r.send(t, 0, numberedLines(1, 50))
		r.send(t, 1, "key")
		r.wants(t, 1, "key")
		_ = r.c.Close()
		waitUntil(t, func() bool {
			r.d.clientsMu.Lock()
			defer r.d.clientsMu.Unlock()
			return len(r.d.clients) == 0
		}, "the client that left is off the list")
		other := attachTUI(t, r.sock, "work")
		other.StartReadLoop()
		if _, err := other.GetTerminalState(r.pty[1].ID, 0, 0); err != nil {
			t.Error(err)
		}
		if got := r.d.openConns.Load(); got != 2 {
			t.Errorf("%d connections have a place, want the new one and the one whose input waits", got)
		}
		_ = other.Close()
		release()
		r.wants(t, 0, numberedLines(0, 50))
		waitUntil(t, func() bool { return r.d.openConns.Load() == 0 }, "the place of the connection is free")
	})
	t.Run("another session", func(t *testing.T) {
		r := newInputRig(t)
		makeSessionWithWindow(t, r.d, "other")
		release := r.hold(0)
		defer release()
		r.send(t, 0, numberedLines(0, 1))
		r.send(t, 0, numberedLines(1, 50))
		if _, err := r.c.SwitchSession("other", 80, 24); err != nil {
			t.Fatal(err)
		}
		release()
		r.wants(t, 0, numberedLines(0, 50))
	})
	t.Run("a prompt", func(t *testing.T) {
		r := newInputRig(t)
		began := time.Now()
		release := r.pty[0].deliveryHold.take()
		r.send(t, 0, "mine")
		r.send(t, 1, "key")
		r.wants(t, 1, "key")
		if took := time.Since(began); took > deliveryHoldMax/2 {
			t.Errorf("the other pane waited %v for the prompt", took)
		}
		release()
		r.wants(t, 0, "mine")
	})
}

// TestAStopDoesNotWaitForAPaneThatDoesNotRead: a stop ends the panes, and that
// ends the write. It once waited 5 s for the write first.
func TestAStopDoesNotWaitForAPaneThatDoesNotRead(t *testing.T) {
	r := newInputRig(t)
	release := r.hold(0)
	defer release()
	r.send(t, 0, "held")
	r.send(t, 1, "key")
	r.wants(t, 1, "key")
	began := time.Now()
	r.d.Stop()
	if took := time.Since(began); took > 4*time.Second {
		t.Errorf("the stop took %v", took)
	}
}

// TestInputThatWaitsWhenAClientEnds: input that waits goes on after a client
// that left by itself, and is dropped for a client that the daemon closed. A
// write that fails hard leaves nothing to wait for.
func TestInputThatWaitsWhenAClientEnds(t *testing.T) {
	for _, tc := range []struct {
		name         string
		end          func(*connState)
		broken, want bool
	}{
		{name: "left", end: func(cs *connState) { cs.inputsKept.Store(cs.open()); cs.drop() }, want: true},
		{name: "closed", end: func(cs *connState) { cs.drop(); cs.inputsKept.Store(cs.open()) }},
		{name: "broken", end: (*connState).drop, broken: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, client := net.Pipe()
			defer func() { _ = client.Close() }()
			cs := &connState{conn: server, clientID: tc.name, done: make(chan struct{})}
			ran, open := false, make(chan struct{})
			line := &inputLine{waiting: []func(){func() { ran = true }}}
			cs.inputLines = map[string]*inputLine{"pane": line}
			go cs.runInputLine("pane", line, func() {
				<-open
				if tc.broken {
					panic("a broken write")
				}
			}, make(chan struct{}))
			tc.end(cs)
			close(open)
			over := make(chan struct{})
			go func() { cs.waitInputs(); close(over) }()
			select {
			case <-over:
			case <-time.After(10 * time.Second):
				t.Fatal("the connection still waits for its input")
			}
			if ran != tc.want {
				t.Errorf("the input that waited went in: %v, want %v", ran, tc.want)
			}
		})
	}
}

// TestAFocusReportHoldsNothing: a switch to another app reports the focus to a
// pane that does not read. It once held the client, and then each client that
// reported its focus.
func TestAFocusReportHoldsNothing(t *testing.T) {
	r := newInputRig(t)
	focused, _ := r.sess.focusedPTY()
	held := slices.Index(r.pty[:], focused)
	stuck := r.pty[held]
	stuck.terminalMu.Lock()
	_, _ = stuck.terminal.Write([]byte("\x1b[?1004h"))
	stuck.terminalMu.Unlock()
	if !stuck.FocusReportingOn() {
		t.Fatal("the pane does not ask for focus reports")
	}
	release := r.hold(held)
	defer release()
	began := time.Now()
	for _, focused := range []bool{false, true, false} {
		if err := r.c.ReportHostFocus(focused); err != nil {
			t.Fatal(err)
		}
	}
	r.send(t, 1-held, "key")
	r.wants(t, 1-held, "key")
	done := make(chan struct{})
	go func() {
		r.d.hostFocusMu.Lock()
		r.d.setViewerFocusLocked(r.sess, "viewer", stuck.windowID)
		r.d.hostFocusMu.Unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a viewer waits for the pane")
	}
	t.Logf("the other pane had its key after %v", time.Since(began))
	release()
	want := focusOutReport + focusInReport + focusOutReport + focusInReport
	waitUntil(t, func() bool { return len(r.got(held)) >= len(want) }, "the pane has its reports")
	if got := r.got(held); got != want {
		t.Errorf("the pane got %q, want %q", got, want)
	}
}

// TestTextForAPaneThatDoesNotReadIsRefused: text that a caller sends to a pane
// that takes no input is refused after paneWriteWait, and is not typed later.
// The caller once gave up first, and the text went in when the program read.
func TestTextForAPaneThatDoesNotReadIsRefused(t *testing.T) {
	old := paneWriteWait
	paneWriteWait = 300 * time.Millisecond
	defer func() { paneWriteWait = old }()
	r := newInputRig(t)
	for _, x := range []*paneExpect{nil, {}} {
		release := r.hold(0)
		n, err := r.d.writeExpecting(r.sess, r.pty[0], x, []byte("late"))
		if n != 0 || !errors.Is(err, errPaneInputBusy) {
			t.Errorf("the text went in: %d bytes, %v", n, err)
		}
		r.pty[0].largeSince.Store(time.Now().Add(time.Minute).UnixNano())
		taken := make(chan error, 1)
		go func() {
			_, err := r.d.writeExpecting(r.sess, r.pty[0], x, []byte("slow"))
			taken <- err
		}()
		select {
		case err := <-taken:
			t.Errorf("the text did not wait for a pane that reads slowly: %v", err)
		case <-time.After(3 * paneWriteWait):
		}
		r.pty[0].largeSince.Store(0)
		release()
		if err := <-taken; err != nil && !errors.Is(err, errPaneInputBusy) {
			t.Error(err)
		}
	}
	if _, err := r.d.writeExpecting(r.sess, r.pty[0], nil, []byte("end")); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return strings.HasSuffix(r.got(0), "end") }, "the pane has the last text")
	if got := r.got(0); got != "slowslowend" {
		t.Errorf("the pane got %q", got)
	}
}

// TestInputForAStuckPaneHasALimit: input that waits for one pane is refused
// over the limit, and what was taken goes in whole.
func TestInputForAStuckPaneHasALimit(t *testing.T) {
	r := newInputRig(t)
	release := r.hold(0)
	defer release()
	server, client := net.Pipe()
	defer func() { _ = server.Close(); _ = client.Close() }()
	cs := &connState{conn: server, clientID: "limit", sessionID: r.sess.ID, done: make(chan struct{})}
	refused := make(chan uint64, 100)
	go func() {
		for {
			m, err := ReadMessage(client)
			if err != nil {
				return
			}
			var p ErrorPayload
			if m.Type == MsgError && m.ParsePayload(&p) == nil && p.Code == ErrCodeBusy {
				refused <- m.ReqID
			}
		}
	}()
	for i := range 40 {
		part := numberedLines(i*5000, (i+1)*5000)
		msg := &Message{Type: MsgInput, ReqID: uint64(i + 1), Payload: append([]byte(r.pty[0].ID), part...)}
		if err := r.d.takeInput(cs, msg); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, func() bool { return len(refused) >= 4 }, "the input over the limit is refused")
	release()
	waitUntil(t, func() bool { return len(r.got(0)) >= inputWaitMax-50000 }, "the input that was taken is in")
	cs.waitInputs()
	got := r.got(0)
	if taken := 40 - len(refused); len(got) != taken*35000 {
		t.Errorf("the pane got %d bytes for %d inputs", len(got), taken)
	}
	if !bytes.Equal([]byte(got), []byte(numberedLines(0, len(got)/7))) {
		t.Error("the input has a hole or another order")
	}
	if len(cs.inputLines) != 0 {
		t.Error("a line is left")
	}
}
