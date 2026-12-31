package app

import (
	"io"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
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

// TestBlockedReplyDrawsOneFrame has the key timer end while the terminal still
// takes the last frame and the reply waits for it.
func TestBlockedReplyDrawsOneFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := make(blockedReplyWriter)
		m, keyDue := keyTimedOS(t, b, 60)
		before := m.tickStats.Composed
		time.Sleep(time.Millisecond)
		pressKey(m, 'a')
		time.Sleep(time.Millisecond)
		echoTo(m, "a")
		m.Update(PTYDataMsg{})
		keyFrame(m)
		time.Sleep(keyFrameWait - time.Millisecond)
		keyDue()
		time.Sleep(11 * time.Millisecond)
		if m.frameRate.dueArmed {
			m.Update(frameDueMsg{})
			keyFrame(m)
		}
		time.Sleep(10 * time.Millisecond)
		close(b)
		synctest.Wait()
		if len(m.PTYDataChan) != 1 {
			t.Fatal("the terminal took the frame and the client got no signal")
		}
		<-m.PTYDataChan
		m.Update(PTYDataMsg{})
		keyFrame(m)
		if n := m.tickStats.Composed - before; n != 1 || m.Windows[0].HasNewOutput.Load() {
			t.Fatalf("one reply drew %d frames, want 1", n)
		}
	})
}

// TestOnlyFourReadsDrawEarly has a pane go on printing after its reply. The
// output after the fourth read follows the frame rate.
func TestOnlyFourReadsDrawEarly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := keyTimedOS(t, io.Discard, 10)
		w := terminal.NewDaemonWindow("a", "a", 0, 0, 80, 24, 0, "a", m.PTYDataChan, 100)
		defer w.Close()
		w.Workspace = m.CurrentWorkspace
		w.SetFrameInterval(m.framePeriod())
		m.Windows = []*terminal.Window{w}
		m.FocusedWindow = 0
		time.Sleep(200 * time.Millisecond)
		w.HasNewOutput.Store(false)
		m.frameRate.lastCompose = time.Now()
		time.Sleep(time.Millisecond)
		m.KeyWentToPane()
		for read := 1; read <= 5; read++ {
			time.Sleep(5 * time.Millisecond)
			w.WriteOutputAsync([]byte("x"))
			synctest.Wait()
			if len(m.PTYDataChan) != 1 {
				t.Fatalf("read %d did not wake the client", read)
			}
			<-m.PTYDataChan
			_, changed, due := m.takePaneOutput(time.Now())
			if want := read <= 4; changed != want || (due == nil) != want {
				t.Fatalf("read %d: drawn early %v, want %v", read, changed, want)
			}
		}
	})
}

// TestClosedPaneLeavesNoReplyFrame closes the pane that got the key. The pane
// that then has the focus got no key, so its output follows the frame rate.
func TestClosedPaneLeavesNoReplyFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := keyTimedOS(t, io.Discard, 10)
		w := terminal.NewDaemonWindow("b", "b", 0, 0, 80, 24, 1, "b", nil, 100)
		defer w.Close()
		w.Workspace = m.CurrentWorkspace
		m.Windows = append(m.Windows, w)
		time.Sleep(time.Millisecond)
		m.KeyWentToPane()
		m.Windows = m.Windows[1:]
		m.FocusedWindow = 0
		time.Sleep(9 * time.Millisecond)
		w.HasNewOutput.Store(true)
		if _, changed, due := m.takePaneOutput(time.Now()); changed || due == nil {
			t.Fatal("a pane that got no key drew early")
		}
	})
}
