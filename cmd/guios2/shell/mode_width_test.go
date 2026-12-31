package shell

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
)

func TestCompactPageUsesWindowWidth(t *testing.T) {
	st := store.New(nil)
	sh := New(st, Options{ModeActive: func() bool { return true }, ModeTopBar: func() { ui.Text("Return") }, ModeView: func() { ui.Text("Detail") }})
	tt := ui.NewTester(sh.View, 480, 320)
	defer tt.Close()
	tt.SetTitleBar(ui.TitleBar{Left: 76, Height: 48})
	tt.Frame()
	check := func(wide bool) {
		tt.Advance(time.Second)
		b, ok := tt.Find("Detail")
		if !ok || (b.X >= 180) != wide {
			t.Errorf("wide %v detail %v", wide, b)
		}
		r, ok := tt.Find("Return")
		if !ok || r.X < 76 {
			t.Errorf("return button under title controls %v", r)
		}
	}
	check(false)
	tt.Resize(640, 400)
	tt.Frame()
	check(true)
	sh.SidebarShown.Set(false)
	tt.Frame()
	check(false)
}
