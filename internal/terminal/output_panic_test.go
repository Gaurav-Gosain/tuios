package terminal

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"tuios.dev/vt"
)

type panicTerminal struct{ vt.Terminal }

func (panicTerminal) Write([]byte) (int, error) { panic("emulator fault") }

func TestOutputWriterPanicReleasesIOLock(t *testing.T) {
	w := NewDaemonWindow("panic", "pane", 0, 0, 80, 24, 0, "pty-panic", make(chan struct{}, 1), config.DefaultScrollbackLines)
	w.ioMu.Lock()
	w.Terminal = panicTerminal{w.Terminal}
	w.ioMu.Unlock()

	w.WriteOutputAsync([]byte("x"))
	deadline := time.Now().Add(5 * time.Second)
	for w.writesBegun.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	for !w.ioMu.TryLock() {
		if time.Now().After(deadline) {
			t.Fatal("the I/O lock is still held after the emulator panicked")
		}
		time.Sleep(time.Millisecond)
	}
	w.ioMu.Unlock()
	w.Close()
}
