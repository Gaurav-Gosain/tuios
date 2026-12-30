package phone_test

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestPaneMenuClearsTheHinge(t *testing.T) {
	const hinge = 421
	d := device{name: "fold", w: 701, h: 841, top: 24, bottom: 20}
	r := openPane(t, d, "w1", func(b *phonetest.Backend) {
		b.Fold = phone.Fold{Posture: appui.Tabletop, Hinge: appui.Rect{Y: hinge, W: d.w}, Separating: true}
	})
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.pass(time.Second)
	r.press("Menu of auth-refresh")
	r.pass(time.Second)
	for _, typing := range []bool{false, true} {
		r.keyboard(typing)
		info, ok := r.AccessByRole(ui.RoleDialog, "Menu")
		b := info.UnclippedBounds
		if !ok || b.Y < d.top || b.H < 180 || b.Y+b.H > hinge {
			t.Fatalf("Keyboard open %t, menu at %v crosses the fold or leaves too little space", typing, b)
		}
		r.Scroll(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H - 64}, 0, 1600)
		r.pass(time.Second)
		close := r.box("Close the pane")
		if close.H < 44 || close.Y+close.H > hinge {
			t.Fatalf("Keyboard open %t, last action at %v", typing, close)
		}
	}
}

func TestFileMenuClearsTheHinge(t *testing.T) {
	d := device{name: "fold", w: 701, h: 841, top: 24, bottom: 20}
	for _, scale := range []float32{1, 2} {
		r := open(t, d, func(b *phonetest.Backend) {
			b.Fold = phone.Fold{Posture: appui.Tabletop, Hinge: appui.Rect{Y: d.h / 2, W: d.w}, Separating: true}
		})
		r.walk("More", "Files", "web", "More for README.md")
		r.SetPreferences(ui.Preferences{TextScale: scale})
		r.settle()
		close, first := r.box("Close"), r.box("Open")
		if close.Y < d.top || close.H < 44 || first.H < 44 || first.Y+first.H > d.h/2 {
			t.Fatalf("At scale %g, Close is at %v and Open is at %v", scale, close, first)
		}
		for range 3 {
			r.Scroll(first.Center(), 0, 2400)
			r.settle()
		}
		last := r.box("Move to the trash")
		if last.H < 44 || last.Y+last.H > d.h/2 || close != r.box("Close") {
			t.Fatalf("At scale %g, the last action is at %v and Close moves from %v to %v", scale, last, close, r.box("Close"))
		}
	}
}

func TestMenusStayOnOneSideOfTheFold(t *testing.T) {
	for _, tc := range []struct {
		title, action string
		width         float32
	}{
		{"README.md", "Move to the trash", 673},
		{"Menu", "Close the pane", 841},
	} {
		t.Run(tc.title, func(t *testing.T) {
			d := device{name: "book", w: tc.width, h: 841, top: 24, bottom: 20}
			hinge := appui.Rect{X: d.w/2 - 9, W: 18, H: d.h}
			book := func(b *phonetest.Backend) {
				b.Fold = phone.Fold{Posture: appui.Book, Hinge: hinge, Separating: true}
			}
			var r *rig
			if tc.title == "Menu" {
				p := openPane(t, d, "w1", book)
				p.press("Menu of auth-refresh")
				p.pass(time.Second)
				r = p.rig
			} else {
				r = open(t, d, book)
				r.walk("More", "Files", "web", "More for README.md")
			}
			r.SetPreferences(ui.Preferences{TextScale: 2})
			r.SetInsets(d.top, 0, 312, 0)
			r.settle()
			menu, ok := r.AccessByRole(ui.RoleDialog, tc.title)
			b := menu.UnclippedBounds
			if !ok || b.W < 280 || b.X < 0 || b.X+b.W > d.w || b.X < hinge.X+hinge.W && b.X+b.W > hinge.X {
				t.Fatalf("Menu at %v. Fold at %v.", b, hinge)
			}
			close := r.box("Close")
			for range 3 {
				r.Scroll(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H - 64}, 0, 2400)
				r.settle()
			}
			last := r.box(tc.action)
			if close.H < 44 || close != r.box("Close") || last.H < 44 || last.Y+last.H > d.h-312 || last.X < b.X || last.X+last.W > b.X+b.W {
				t.Fatalf("Close at %v, last action at %v, menu at %v", close, last, b)
			}
		})
	}
}
