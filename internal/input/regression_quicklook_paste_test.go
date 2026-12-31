package input

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
)

func TestStandalonePreviewTakesPaste(t *testing.T) {
	o := &app.OS{Mode: app.TerminalMode}
	o.OpenQuickLookPath("a.txt", 0, false)
	if !o.QuickLookFree() {
		t.Fatal("The preview did not open.")
	}
	if _, taken := pasteTakenByOverlay(o, "sample"); !taken {
		t.Fatal("The pane received a paste during preview.")
	}
	o.CloseQuickLook()
	if _, taken := pasteTakenByOverlay(o, "sample"); taken {
		t.Fatal("The closed preview took a paste.")
	}
}
