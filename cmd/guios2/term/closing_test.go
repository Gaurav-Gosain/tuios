package term

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"testing"
)

func TestCloseDuringAttach(t *testing.T) {
	loadLib(t)
	l := newFakeLink()
	p := New("p", client.Local{NoStart: true}, settings.Default())
	release := make(chan struct{})
	p.open = func() (link, error) { <-release; return l, nil }
	tt := ui.NewTester(func() { p.View() }, 400, 200)
	defer tt.Close()
	tt.Frame()
	p.Close()
	close(release)
	if !settle(tt, func() bool { return p.State.Peek() == Ended || p.State.Peek() == Live }) || p.Terminal() != nil || p.State.Peek() != Ended {
		t.Fatalf("closed pane returned in state %v", p.State.Peek())
	}
}
