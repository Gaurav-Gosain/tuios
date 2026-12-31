package phone_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

var landscapeTablet = device{"landscape tablet", 1024, 768, 24, 0, 20, 0}

func tabletTerminals(t *testing.T) *rig {
	t.Helper()
	r := openSet(t, landscapeTablet, phone.Hooks{}, onlyTerminals(), plainPanes)
	r.a.SetTab(phone.TabTerminal)
	r.until("split terminal", func() bool { return r.onScreen("Terminal logs") && r.onScreen("Terminal build") })
	r.settle()
	return r
}

func TestTabletPaneSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		r := tabletTerminals(t)
		r.SetDark(dark)
		r.settle()
		left, right := r.box("Terminal build"), r.box("Terminal logs")
		for _, name := range []string{"logs", "build"} {
			r.tap("Terminal " + name)
			im := r.Image()
			for _, label := range []string{"build", "logs"} {
				info, ok := r.AccessNamed("Terminal " + label)
				if !ok || info.Selected != (name == label) {
					t.Errorf("after selecting %s, %s selected=%v", name, label, info.Selected)
				}
				b := info.Bounds
				ink := im.RGBAAt(int(b.X+1), int(b.Y+b.H/2))
				base := im.RGBAAt(int(b.X+5), int(b.Y+b.H/2))
				delta := int(ink.B) - int(ink.G) - int(base.B) + int(base.G)
				if (delta > 25) != (name == label) {
					t.Errorf("dark %t: after selecting %s, %s edge %v, ground %v", dark, name, label, ink, base)
				}
			}
			if left != r.box("Terminal build") || right != r.box("Terminal logs") {
				t.Fatal("selecting a pane changed the terminal size")
			}
		}
	}
}

func TestTabletNoticeLeavesOutputVisible(t *testing.T) {
	d := landscapeTablet
	r := tabletTerminals(t)
	r.tap("Enlarge logs")
	for _, bottom := range []float32{312, d.bottom} {
		r.SetInsets(d.top, 0, bottom, 0)
		r.settle()
		pane := r.box("Terminal logs")
		r.a.Toast("The pane build closed.")
		r.pass(time.Second)
		note, ok := r.Find("The pane build closed.")
		if !ok || note.Y < d.top || note.Y+note.H > pane.Y || r.box("Terminal logs") != pane {
			t.Errorf("notice %v covers terminal %v or moved it", note, pane)
		}
	}
}

func TestTabletSessionFoldersFit(t *testing.T) {
	d := landscapeTablet
	r := openSet(t, d, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) {
		ask(b, "capture-pane", map[string]any{"content": strings.Repeat("building\n", 12) + "Build passed"})
	})
	r.until("four previews", func() bool {
		n := 0
		for _, s := range r.Texts() {
			if s == "Build passed" {
				n++
			}
		}
		return n == 4
	})
	r.settle()
	for _, name := range []string{"web,", "api,", "infra,", "tuios,"} {
		found := false
		for _, n := range r.AccessAll() {
			if strings.HasPrefix(n.Name, name) && n.Role == ui.RoleButton {
				found = true
				b := n.UnclippedBounds
				if b.Y+b.H > d.h-d.bottom || n.Offscreen {
					t.Errorf("%s ends at %.1f, screen ends at %.1f", name, b.Y+b.H, d.h-d.bottom)
				}
			}
		}
		if !found {
			t.Errorf("missing %s", name)
		}
	}
}

func TestTabletReviewColumnFits(t *testing.T) {
	d := landscapeTablet
	r := theBoard(t, d)
	const lastAnswer = "Answer: Refresh the login before it ends"
	r.until("review", func() bool { return r.onScreen(lastAnswer) && r.onScreen("Review") })
	r.settle()
	if b := r.box(lastAnswer); b.H < 44 {
		t.Errorf("the second answer has only %.1f points to tap", b.H)
	}
	for _, n := range r.AccessAll() {
		if n.Role == ui.RoleGroup && n.Name == "Review" {
			b := n.UnclippedBounds
			if b.X+b.W > d.w-8 {
				t.Errorf("Review ends at %.1f on a %.0f point screen", b.X+b.W, d.w)
			}
			return
		}
	}
	t.Fatal("missing Review column")
}
