package app

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	"github.com/charmbracelet/colorprofile"
)

// TestBusyPaneDoesNotShowAFrameFromBeforeItsCells draws a pane from its text,
// then from its cells, and then renders while the output writer holds the
// pane's I/O lock. The text render kept a last frame for that case. The pane
// changed after it, so the busy frame must not show it. The frame must not
// wait for the lock either: it draws the cells the pane drew last.
func TestBusyPaneDoesNotShowAFrameFromBeforeItsCells(t *testing.T) {
	orig := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = orig })

	m := tiledKeystrokeOS(t, 2, 120, 40)
	w := m.Windows[0]
	write := func(s string) {
		w.LockIO()
		_, _ = w.Terminal.Write([]byte(s))
		w.UnlockIO()
		w.MarkContentDirty()
		m.renderSkipped = false
	}
	write("\x1b[2J\x1b[5;3HOLDFRAME")
	_ = m.View()

	m.UseScreen(writerFunc((&bytes.Buffer{}).Write), []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
	t.Cleanup(m.CloseScreen)
	write("\x1b[2J\x1b[5;3HNEWFRAME")
	_ = m.View()
	m.screen.Commit()
	if pd := m.direct.draws[w.ID]; pd == nil || pd.gen != m.direct.gen {
		t.Fatal("the pane was not drawn from its cells")
	}

	w.LockIO()
	unlocked := make(chan struct{})
	go func() {
		time.Sleep(2 * time.Second)
		w.UnlockIO()
		close(unlocked)
	}()
	w.MarkContentDirty()
	m.renderSkipped = false
	start := time.Now()
	_ = m.View()
	waited := time.Since(start)
	<-unlocked
	if waited > time.Second {
		t.Fatalf("the frame waited %v for the lock of a busy pane", waited)
	}
	var sb strings.Builder
	for y := range m.renderCanvas.H {
		for _, c := range m.renderCanvas.Row(y) {
			sb.WriteString(m.renderCanvas.Tab.Text(c))
		}
		sb.WriteByte('\n')
	}
	text := sb.String()
	if strings.Contains(text, "OLDFRAME") {
		t.Fatalf("a busy pane shows the frame from before its cells:\n%s", text)
	}
	if !strings.Contains(text, "NEWFRAME") {
		t.Fatalf("a busy pane does not show its current frame:\n%s", text)
	}
}
