package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

func TestPaneOutputWhileTyping(t *testing.T) {
	m := newNarrowOS(t, 120, 40)
	m.Settings.NormalFPS = 120
	m.Windows = nil
	for _, id := range []string{"focused", "animation"} {
		w := &terminal.Window{ID: id, Workspace: m.CurrentWorkspace, Terminal: vt.NewEmulator(40, 10), DaemonMode: true}
		m.Windows = append(m.Windows, w)
	}
	m.FocusedWindow = 0
	now := time.Now()
	m.frameRate.lastCompose = now
	m.frameRate.lastAnswered = now
	m.Windows[1].HasNewOutput.Store(true)
	_, changed, _ := m.takePaneOutput(now.Add(2 * time.Millisecond))
	if !changed || m.Windows[1].HasNewOutput.Load() {
		t.Fatal("the animation frame waited for unrelated input")
	}
	if m.frameRate.lastCompose != now {
		t.Fatal("early output delayed the next scheduled frame")
	}
}
