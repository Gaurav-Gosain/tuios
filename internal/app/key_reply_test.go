package app

import (
	"io"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
)

func keyTimedOS(t *testing.T, out io.Writer, fps int) (*OS, func()) {
	t.Helper()
	paneKeyHandler(t)
	m := keyPaneOS(t, out)
	m.PTYDataChan = make(chan struct{}, 1)
	m.Settings.NormalFPS = fps
	keyFrame(m)
	synctest.Wait()
	m.frameRate.program = tea.NewProgram(keyDueSink{}, tea.WithInput(nil), tea.WithOutput(io.Discard))
	m.frameRate.idle = true
	due := make(chan struct{}, 1)
	m.frameRate.keyTimer = time.AfterFunc(time.Hour, func() { due <- struct{}{} })
	m.frameRate.keyTimer.Stop()
	m.frameRate.lastCompose = time.Now()
	return m, func() {
		t.Helper()
		synctest.Wait()
		if len(due) == 0 {
			t.Fatal("the key timer is not due")
		}
		<-due
		m.Update(keyFrameDueMsg{})
		keyFrame(m)
	}
}

// TestReplyAfterTheKeyTimerIsDrawnAtOnce has a pane that answers a key after
// the client drew the frame for a silent key, soon after another pane's frame.
func TestReplyAfterTheKeyTimerIsDrawnAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, keyDue := keyTimedOS(t, io.Discard, 10)
		time.Sleep(time.Millisecond)
		pressKey(m, 'a')
		time.Sleep(keyFrameWait)
		keyDue()
		time.Sleep(4 * time.Millisecond)
		before := m.tickStats.Composed
		echoTo(m, "a")
		m.Update(PTYDataMsg{})
		keyFrame(m)
		if n := m.tickStats.Composed - before; n != 1 || m.Windows[0].HasNewOutput.Load() {
			t.Fatalf("the reply 13 ms after the last frame drew %d frames, want 1", n)
		}
	})
}
