package app

import (
	"io"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestAttachedReplyDuringBackgroundFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wake := make(chan struct{}, 1)
		w := terminal.NewDaemonWindow("one", "one", 0, 0, 80, 24, 0, "pty", wake, 100)
		defer w.Close()
		w.SetFrameInterval(time.Second / 60)
		w.DaemonWriteFunc = func([]byte) error { return nil }
		m := &OS{Windows: []*terminal.Window{w}, CurrentWorkspace: w.Workspace}
		write := func(data string, want bool) {
			t.Helper()
			w.WriteOutputAsync([]byte(data))
			synctest.Wait()
			select {
			case <-wake:
				if !want {
					t.Fatalf("%q bypassed the frame interval", data)
				}
			default:
				if want {
					t.Fatalf("%q waited for the next frame", data)
				}
			}
			w.HasNewOutput.Store(false)
		}
		write("first", true)
		write("background", false)
		if err := w.SendInput([]byte("a")); err != nil {
			t.Fatal(err)
		}
		m.noteAnsweredInput(tea.KeyPressMsg{Code: 'a'})
		m.KeyWentToPane()
		synctest.Wait()
		if len(wake) > 0 {
			t.Fatal("the key alone signaled output")
		}
		time.Sleep(300 * time.Microsecond)
		write("answer", true)
		time.Sleep(100 * time.Microsecond)
		write("more", true)
		time.Sleep(100 * time.Microsecond)
		write("third", true)
		time.Sleep(100 * time.Microsecond)
		write("fourth", true)
		time.Sleep(100 * time.Microsecond)
		write("tail", false)
		time.Sleep(time.Second / 60)
		synctest.Wait()
		if len(wake) != 1 {
			t.Fatal("the last update never arrived")
		}
	})
}

type blockedReplyWriter chan struct{}

func (b blockedReplyWriter) Write(p []byte) (int, error) { <-b; return len(p), nil }

func TestBlockedScreenPacesPaneReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := make(blockedReplyWriter)
		m := keyPaneOS(t, b)
		defer close(b)
		keyFrame(m)
		synctest.Wait()
		m.Settings.NormalFPS = 60
		now := time.Now()
		m.frameRate.lastCompose = now
		m.noteAnsweredInput(tea.KeyPressMsg{Code: 'a'})
		m.KeyWentToPane()
		echoTo(m, "a")
		if open, changed, due := m.takePaneOutput(now.Add(time.Millisecond)); open || changed || due == nil {
			t.Fatal("a reply bypassed pacing while the terminal write was blocked")
		}
		if _, changed, _ := m.takePaneOutput(now.Add(time.Second / 60)); !changed {
			t.Fatal("the next regular frame lost the reply")
		}
	})
}

func TestPaneReplyLeavesOtherPanesPaced(t *testing.T) {
	m := keyPaneOS(t, io.Discard)
	m.Windows[0].HasNewOutput.Store(false)
	now := time.Now()
	m.frameRate.lastCompose = now
	m.noteAnsweredInput(tea.KeyPressMsg{Code: 'a'})
	m.KeyWentToPane()
	w := terminal.NewDaemonWindow("two", "two", 0, 0, 80, 24, 1, "two", nil, 100)
	defer w.Close()
	w.Workspace = m.CurrentWorkspace
	m.Windows = append(m.Windows, w)
	w.HasNewOutput.Store(true)
	if _, changed, due := m.takePaneOutput(now.Add(time.Millisecond)); changed || due == nil {
		t.Fatal("unrelated output used the reply frame")
	}
	echoTo(m, "a")
	if _, changed, _ := m.takePaneOutput(now.Add(2 * time.Millisecond)); !changed || w.HasNewOutput.Load() {
		t.Fatal("the reply did not carry the pending background frame")
	}
}

func TestPaneReplyAfterWriterDrains(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := make(blockedReplyWriter)
		m := keyPaneOS(t, b)
		m.PTYDataChan = make(chan struct{}, 1)
		keyFrame(m)
		synctest.Wait()
		m.Settings.NormalFPS = 60
		now := time.Now()
		m.frameRate.lastCompose = now
		m.noteAnsweredInput(tea.KeyPressMsg{Code: 'a'})
		m.KeyWentToPane()
		echoTo(m, "a")
		_, changed, _ := m.takePaneOutput(now.Add(time.Millisecond))
		close(b)
		synctest.Wait()
		if changed || len(m.PTYDataChan) != 1 {
			t.Fatal("the blocked reply did not wait for the writer to drain")
		}
		if _, changed, _ := m.takePaneOutput(now.Add(2 * time.Millisecond)); !changed {
			t.Fatal("the reply waited for the next frame after the writer drained")
		}
	})
}
