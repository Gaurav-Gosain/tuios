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

func TestTabletKeyFaces(t *testing.T) {
	r := tabletTerminals(t)
	r.SetInsets(landscapeTablet.top, 0, 312, 0)
	r.settle()
	esc := r.box("Esc")
	labels := 0
	for _, key := range r.AccessAll() {
		if key.Bounds.Y != esc.Y || key.Offscreen {
			continue
		}
		switch key.Name {
		case "Home", "PgUp", "PgDn":
			labels++
			if key.Bounds.W < 52 {
				t.Errorf("%s has only %.1f points", key.Name, key.Bounds.W)
			}
		}
	}
	if labels != 3 {
		t.Errorf("saw %d of three navigation keys", labels)
	}
	pic := r.Image()
	for _, name := range []string{"Esc", "Keyboard"} {
		b := r.box(name)
		x, y := int(b.Center().X), int(b.Y)
		if pic.RGBAAt(x, y-2) != pic.RGBAAt(x, y) {
			t.Errorf("%s has less than four points of padding", name)
		}
	}
}

func TestTabletNoticeFitsHeader(t *testing.T) {
	r := tabletTerminals(t)
	r.a.Toast("The pane build closed.")
	r.pass(time.Second)
	for _, n := range r.AccessAll() {
		if n.Role == ui.RoleStatus {
			b := n.Bounds
			above, below := b.Y-landscapeTablet.top, landscapeTablet.top+56-b.Y-b.H
			if above < 8 || above != below {
				t.Fatalf("notice has %.1f above and %.1f below", above, below)
			}
			return
		}
	}
	t.Fatal("no notice")
}

func TestTabletBoardInsets(t *testing.T) {
	r := theBoard(t, landscapeTablet)
	const title = "Fix the upload test that fails now and then"
	r.until("question", func() bool { return r.onScreen("Answer: " + title) })
	r.settle()
	label, ok := r.Find(title)
	answer := r.box("Answer: " + title)
	if !ok || answer.X != label.X {
		t.Errorf("title at %v and answer at %v", label, answer)
	}
}

func TestTabletBoardIndicators(t *testing.T) {
	r := theBoard(t, landscapeTablet)
	const name = "Answer: Refresh the login before it ends"
	r.until("question", func() bool { return r.onScreen(name) })
	r.settle()
	var col ui.Rect
	for _, n := range r.AccessAll() {
		if n.Role == ui.RoleGroup && n.Name == "Needs you" {
			col = n.Bounds
		}
	}
	if col.W == 0 {
		t.Fatal("no Needs you column")
	}
	if err := r.Hover(name); err != nil {
		t.Fatal(err)
	}
	r.settle()
	pic := r.Image()
	x, y := int(col.X+col.W), int(col.Center().Y)
	edge := int(col.Y + col.H)
	at := int(col.X + 48)
	if pic.RGBAAt(at, edge-12) == pic.RGBAAt(at, edge-16) {
		t.Error("the cut card has no fade")
	}
	r.Scroll(col.Center(), 0, 10)
	r.Advance(90 * time.Millisecond)
	move := r.Image()
	r.Advance(time.Second)
	rest := r.Image()
	count := 0
	for i := x - 8; i < x; i++ {
		if move.RGBAAt(i, y) != rest.RGBAAt(i, y) {
			count++
		}
	}
	if count != 2 {
		t.Errorf("vertical indicator spans %d points", count)
	}
	r.Scroll(col.Center(), 100, 0)
	r.Advance(90 * time.Millisecond)
	move = r.Image()
	r.Advance(time.Second)
	rest = r.Image()
	count = 0
	for i := edge; i < int(landscapeTablet.h-landscapeTablet.bottom); i++ {
		if move.RGBAAt(at, i) != rest.RGBAAt(at, i) {
			count++
		}
	}
	if count != 2 {
		t.Errorf("horizontal indicator spans %d points", count)
	}
}

func TestPhoneNavigationKeysStayTogether(t *testing.T) {
	s := onlyTerminals()
	s.KeyBar = phone.KeyBarAlways
	r := openSet(t, aPhone, phone.Hooks{}, s, plainPanes)
	r.a.SetTab(phone.TabTerminal)
	r.until("key bar", func() bool { return r.onScreen("Next key page") })
	r.tap("Next key page")
	for _, name := range []string{"Alt", "^C", "Home", "End", "PgUp", "PgDn"} {
		if !r.onScreen(name) {
			t.Errorf("%s is missing on the second page", name)
		}
	}
	r.tap("Next key page")
	for _, name := range []string{"Sessions", "Commands", "Last pane", "Find"} {
		if !r.onScreen(name) {
			t.Errorf("%s is missing on the third page", name)
		}
	}
}
