//go:build mygo0

package phone

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type viewBackend struct {
	lookBackend
	term *termview.Term
}

func (b viewBackend) OpenPane(string, string, string, func()) Pane {
	return deniedPane{artPane{b.term}, nil}
}

func viewApp(t *testing.T, rights ...string) (*App, *ui.Tester, viewBackend) {
	t.Helper()
	b, _, _ := talkApp(t, 1, 393, 852)
	b.machine.Rights = only(rights...)
	v := viewBackend{lookBackend{b, t}, termview.New(40, 20, termview.Palette{}, nil)}
	_, _ = v.term.Write([]byte("choose this word"))
	a := New(v, Hooks{}, Settings{KeyBar: KeyBarAlways})
	tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
	a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}, false)
	frames(tt)
	return a, tt, v
}

// TestViewOnlyStaysWhenTheLinkIsLost: a pane that takes no typing keeps its
// line and gets no key bar while the computer cannot be reached.
func TestViewOnlyStaysWhenTheLinkIsLost(t *testing.T) {
	a, tt, b := viewApp(t, "list")
	b.machine.Status = dc.TransportStatus{State: dc.TransportDown}
	a.redraw()
	frames(tt)
	if a.snap.Machines[0].Up() {
		t.Fatal("the app does not know that the link is lost")
	}
	wants(t, tt, "View only. devbox does not let this device type in panes or change them.")
	if a.barFor(Route{Machine: "devbox"}) {
		t.Error("the key bar shows when the link is lost")
	}
}

// TestViewOnlySelectionOffersNoPaste: chosen text in a pane that takes no
// typing can be copied, and the bar of the selection has no Paste.
func TestViewOnlySelectionOffersNoPaste(t *testing.T) {
	for name, rights := range map[string][]string{"list": {"list"}, "write": {"list", "write"}} {
		t.Run(name, func(t *testing.T) {
			_, tt, b := viewApp(t, rights...)
			b.term.SelectWord(b.term.PointAt(13, 0))
			frames(tt)
			wants(t, tt, "Copy")
			if got, want := slices.Contains(tt.Texts(), "Paste"), name == "write"; got != want {
				t.Errorf("Paste shows: %v, want %v", got, want)
			}
		})
	}
}
