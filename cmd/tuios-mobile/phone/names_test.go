//go:build mygo0

package phone

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type twinBackend struct{ emptyBackend }

func (b *twinBackend) Snapshot() Snapshot {
	up := func(name string, sessions ...dc.SessionRow) Machine {
		return Machine{Name: name, Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{Up: true, Opened: 1, Read: 1, Sessions: sessions}}
	}
	return Snapshot{Machines: []Machine{
		up("laptop", dc.SessionRow{ID: "1", Name: "web", Dir: "web"}),
		up("server", dc.SessionRow{ID: "2", Name: "web", Dir: "web"}, dc.SessionRow{ID: "3", Name: "docs", Dir: "docs"}),
	}}
}

// TestHoldOnNothingOffersPaste: a finger held on an empty cell chooses no
// blank. It offers Paste, and the next touch takes that away.
func TestHoldOnNothingOffersPaste(t *testing.T) {
	f := shell(t, 20, 3)
	f.x = 300
	f.down()
	f.tt.Advance(700 * time.Millisecond)
	frames(f.tt)
	f.up()
	frames(f.tt)
	if f.p.Term().HasSelection() || f.tt.HasText("Copy") || !f.tt.HasText("Paste") {
		t.Fatalf("the screen shows %q", f.tt.Texts())
	}
	f.x = 60
	f.down()
	f.up()
	frames(f.tt)
	if f.tt.HasText("Paste") {
		t.Error("Paste stays after another touch")
	}
}

// TestLatestShowsWithAHiddenSelection: chosen text that scrolled away does not
// hide the way back.
func TestLatestShowsWithAHiddenSelection(t *testing.T) {
	f := shell(t, 20, 500)
	f.x = 40
	f.down()
	f.tt.Advance(700 * time.Millisecond)
	frames(f.tt)
	f.up()
	f.y = 200
	for range 4 {
		f.down()
		f.drag(0, 400, 20)
		f.rest()
		f.up()
		f.y = 200
	}
	frames(f.tt)
	if !f.p.Term().HasSelection() || !f.tt.HasText("Latest") {
		t.Fatalf("selection %v, the screen shows %q", f.p.Term().HasSelection(), f.tt.Texts())
	}
}

// TestToastLeavesTheTerminalFree: a message covers no text of the pane.
func TestToastLeavesTheTerminalFree(t *testing.T) {
	for _, wide := range []bool{false, true} {
		a, _, tt := splitView(t, wide)
		a.toast, a.toastAt = "The pane did not close.", a.now()
		frames(tt)
		msg, ok := tt.Find("The pane did not close.")
		if !ok {
			t.Fatal("no message")
		}
		all := tt.AccessAll()
		at := slices.IndexFunc(all, func(n ui.AccessInfo) bool { return strings.Contains(n.Name, "$ git status") })
		if at < 0 {
			t.Fatal("no terminal")
		}
		term := all[at].Bounds
		if msg.Y+msg.H+12 > term.Y {
			t.Errorf("wide %v: the message ends at %v, the terminal starts at %v", wide, msg.Y+msg.H+12, term.Y)
		}
	}
}

