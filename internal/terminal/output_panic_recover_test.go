package terminal

import (
	"bytes"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"tuios.dev/vt"
)

type panicOnMarker struct {
	vt.Terminal
	fired atomic.Bool
}

func (p *panicOnMarker) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte("BOOM")) && p.fired.CompareAndSwap(false, true) {
		panic("emulator fault")
	}
	return p.Terminal.Write(b)
}

func TestOutputWriterGoesOnAfterEmulatorPanic(t *testing.T) {
	w := NewDaemonWindow("panic", "pane", 0, 0, 80, 24, 0, "pty-panic", make(chan struct{}, 1), config.DefaultScrollbackLines)
	defer w.Close()
	inner := w.Terminal
	w.ioMu.Lock()
	w.Terminal = &panicOnMarker{Terminal: inner}
	w.ioMu.Unlock()

	before := EmulatorFaults()
	w.WriteOutputAsync([]byte("\x1b[31mBOOM"))
	deadline := time.Now().Add(5 * time.Second)
	for !w.TakeEmulatorFault() {
		if time.Now().After(deadline) {
			t.Fatal("the pane is not marked for priming after the emulator panicked")
		}
		time.Sleep(time.Millisecond)
	}
	if w.TakeEmulatorFault() {
		t.Error("TakeEmulatorFault does not clear the mark")
	}
	w.WriteOutputAsync([]byte("after"))
	for {
		w.ioMu.Lock()
		line := inner.String()
		w.ioMu.Unlock()
		if strings.HasPrefix(line, "after") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pane stopped taking output after the emulator panicked: %q", line)
		}
		time.Sleep(time.Millisecond)
	}
	if EmulatorFaults() == before {
		t.Error("EmulatorFaults did not count the panic")
	}
}
