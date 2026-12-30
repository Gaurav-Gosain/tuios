package app

import (
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestBusyTerminalCoalescesUntilDrained(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := make(blockedReplyWriter)
		m := keyPaneOS(t, b)
		m.PTYDataChan = make(chan struct{}, 1)
		keyFrame(m)
		synctest.Wait()
		m.Settings.NormalFPS = 60
		m.frameRate.lastCompose = time.Now()
		m.noteAnsweredInput(tea.KeyPressMsg{Code: 'a'})
		m.KeyWentToPane()
		waited := true
		for _, text := range []string{"a", "b", "c"} {
			time.Sleep(20 * time.Millisecond)
			echoTo(m, text)
			open, changed, _ := m.takePaneOutput(time.Now())
			waited = waited && !open && !changed && m.Windows[0].HasNewOutput.Load()
		}
		close(b)
		synctest.Wait()
		if !waited {
			t.Fatal("the client prepared another frame while the previous write was blocked")
		}
		if len(m.PTYDataChan) != 1 {
			t.Fatal("the client did not get one signal after the write")
		}
		if _, changed, _ := m.takePaneOutput(time.Now()); !changed || m.Windows[0].HasNewOutput.Load() {
			t.Fatal("the pending pane did not update when the write finished")
		}
	})
}
