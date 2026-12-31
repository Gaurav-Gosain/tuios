package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestPaneTabStaysUnderFinger(t *testing.T) {
	b := inShells("one", "vim", "build")
	_, tt := openWith(t, b, onePane("one"), nil, 393, 852, 1)
	for range 100 {
		frames(tt)
		if _, ok := tt.AccessByRole(ui.RoleTab, "vim"); ok {
			break
		}
	}
	tab := func() ui.Rect {
		n, ok := tt.AccessByRole(ui.RoleTab, "vim")
		if !ok {
			t.Fatal("missing vim tab")
		}
		return n.Bounds
	}
	tt.Advance(time.Second)
	old := tab()
	tt.ClickAt(old.Center())
	tt.Advance(time.Second)
	if _, ok := tt.AccessNamed("Close vim"); !ok {
		t.Fatal("did not select vim")
	}
	if now := tab(); now.X != old.X {
		t.Errorf("vim jumped from %v to %v", old, now)
	}
}
