package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

type slowLayout struct {
	phone.Backend
	release chan struct{}
}

func (b slowLayout) SetLayout(machine, session string, tree *phone.Tree) error {
	<-b.release
	return b.Backend.SetLayout(machine, session, tree)
}

func TestDragDuringSave(t *testing.T) {
	r := newRig(t, phone.Hooks{}, phone.Settings{})
	release := make(chan struct{})
	r.a.B = slowLayout{r.b, release}
	d := aTablet
	r.Tester = ui.NewTesterWith(r.a.View, d.w, d.h, ui.TesterOptions{Dark: true})
	t.Cleanup(r.Close)
	r.SetInsets(d.top, d.right, d.bottom, d.left)
	r.a.SetTab(phone.TabTerminal)
	r.until("the border", func() bool { return r.onScreen("Border") })
	r.settle()
	left := r.box("Terminal auth-refresh")
	at := r.box("Border").Center()
	at.X = (left.X + left.W + r.box("Terminal shell").X) / 2
	first := ui.Point{X: at.X - 100, Y: at.Y}
	r.pull(at, first)
	r.FingerUp(first)
	r.settle()
	next := ui.Point{X: at.X - 50, Y: at.Y}
	r.pull(first, next)
	close(release)
	r.until("first save", func() bool { return len(r.called("set-layout")) > 0 })
	r.settle()
	r.FingerMove(ui.Point{X: at.X - 30, Y: at.Y})
	r.settle()
	if got := r.box("Terminal auth-refresh").W; got < left.W-32 || got > left.W-28 {
		t.Fatalf("After the save the pane is %.1f points wide. Want %.1f.", got, left.W-30)
	}
	r.FingerCancel()
	r.settle()
	if got := r.box("Terminal auth-refresh").W; got < left.W-102 || got > left.W-98 {
		t.Fatalf("Cancel changed the saved width to %.1f.", got)
	}
}
