package input

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

func TestSelectionCountMatchesYank(t *testing.T) {
	w := &terminal.Window{Terminal: vt.NewWithScrollback(16, 3, 8)}
	defer w.Terminal.Close()
	const text = "界e\u0301"
	_, _ = w.Terminal.Write([]byte(text + "\r\n"))
	cm := &terminal.CopyMode{State: terminal.CopyModeVisualLine, VisualEnd: terminal.Position{Y: 1}}
	fx := &copyModeEffects{}
	fx.yank(cm, w, "Yanked %d chars", "success", 0)
	if !fx.setClipboard || fx.clipboard != text {
		t.Fatalf("selected text = %+q", fx.clipboard)
	}
	if len(fx.notifications) != 1 || fx.notifications[0].message != "Yanked 3 chars" {
		t.Errorf("yank notices = %v", fx.notifications)
	}
}
