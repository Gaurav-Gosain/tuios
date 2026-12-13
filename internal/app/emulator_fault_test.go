package app

import (
	"bytes"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/vt"
)

type faultOnce struct {
	vt.Terminal
	marker []byte
	fired  atomic.Bool
}

func (f *faultOnce) Write(p []byte) (int, error) {
	if bytes.Contains(p, f.marker) && f.fired.CompareAndSwap(false, true) {
		panic("emulator fault")
	}
	return f.Terminal.Write(p)
}

func TestEmulatorPanicPrimesThePaneAgain(t *testing.T) {
	r := newRig(t, 1)
	w := r.win(0)
	ptyID := w.PTYID
	r.feedPTY(ptyID, "echo before-$((1+1))", "before-2")
	r.converge(ptyID)
	if !strings.Contains(clientText(w), "before-2") {
		t.Fatalf("the client does not show the pane before the fault:\n%s", clientText(w))
	}

	w.LockIO()
	w.Terminal = &faultOnce{Terminal: w.Terminal, marker: []byte("FAULT-7")}
	w.UnlockIO()
	r.feedPTY(ptyID, "echo FAULT-$((3+4))", "FAULT-7")
	r.feedPTY(ptyID, "echo after-$((2+3))", "after-5")

	deadline := time.Now().Add(rigWait)
	for {
		r.m.Update(PTYDataMsg{})
		text := clientText(w)
		if strings.Contains(text, "after-5") && strings.Contains(text, "before-2") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("after an emulator panic the client does not show the pane from the daemon again:\n%s", text)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
