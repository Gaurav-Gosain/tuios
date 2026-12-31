package phone_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestTheTabOfTheConversationShows: from a conversation to its terminal, the
// page slides in and the tab of that terminal shows whole, wherever it is in the
// row.
func TestTheTabOfTheConversationShows(t *testing.T) {
	for _, place := range []int{0, 3, 8} {
		t.Run(fmt.Sprint(place), func(t *testing.T) {
			r := openBilling(t, aPhone, 1, func(b *phonetest.Backend) {
				agent := b.Machines[0].State.Agents[2]
				for i := range 9 {
					w := dc.WindowRow{ID: fmt.Sprintf("x%d", i), DisplayName: fmt.Sprintf("terminal-%d", i)}
					if i == place {
						w = dc.WindowRow{ID: agent.Window, DisplayName: agent.Name}
					}
					b.Panes = append(b.Panes, w)
				}
			})
			r.tap("Terminal")
			r.settle()
			r.settle()
			i, ok := r.AccessByRole(ui.RoleTab, "billing-split")
			if !ok {
				t.Fatalf("no tab: %q", r.Texts())
			}
			if u := i.UnclippedBounds; u.X < 0 || u.X+u.W > aPhone.w {
				t.Errorf("the tab is at %v", u)
			}
		})
	}
}

func TestActivePaneAfterReconnectAndRotation(t *testing.T) {
	names := []string{"input", "edit", "pager", "watch", "build", "log", "image", "wide", "arabic", "prompt", "paste", "events"}
	var panes []dc.WindowRow
	for i, name := range names {
		panes = append(panes, dc.WindowRow{ID: name, DisplayName: name, Workspace: i/3 + 1})
	}
	r := openSet(t, device{"phone", 393, 852, 0, 0, 0, 0}, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) { b.Panes = panes })
	r.a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "wide", Title: "wide"}, true)
	r.until("pane list", func() bool { return r.named("Close wide") && r.named("events") })
	check := func(step, name string) {
		t.Helper()
		r.settle()
		tab, ok := r.AccessByRole(ui.RoleTab, name)
		close := r.box("Close " + name)
		if b := tab.UnclippedBounds; !ok || !tab.Selected || tab.Offscreen || b.X < 8 || b.X+b.W > close.X-4 {
			t.Errorf("%s: %s at %v before close at %.1f", step, name, b, close.X)
		}
	}
	check("open", "wide")
	p := ui.Point{X: 298, Y: 400}
	r.Touch(1, ui.TouchBegan, p)
	r.FingerDown(p)
	for range 8 {
		r.Advance(16 * time.Millisecond)
		p.X -= 22
		r.Touch(1, ui.TouchMoved, p)
		r.FingerMove(p)
	}
	r.Touch(1, ui.TouchEnded, p)
	r.FingerUp(p)
	r.until("swipe to arabic", func() bool { return r.named("Close arabic") })
	check("swipe", "arabic")
	r.Advance(3 * time.Second)
	r.Resize(852, 393)
	check("landscape", "arabic")
	r.Advance(3 * time.Second)
	r.Resize(393, 852)
	check("portrait", "arabic")
	up := r.b.Machines[0]
	r.b.Change(func() { r.b.Machines[0] = phonetest.Down(up) })
	r.a.Redraw()
	r.settle()
	r.Scroll(ui.Point{X: 185, Y: 85}, -1100, 0)
	r.Advance(3 * time.Second)
	r.b.Change(func() { r.b.Machines[0] = up })
	r.a.Redraw()
	check("reconnect", "arabic")
}

func TestUprightSessionTitle(t *testing.T) {
	r := openSet(t, device{"tablet", 1024, 768, 24, 0, 20, 0}, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) {
		for i := range 12 {
			name := fmt.Sprintf("term-%d", i)
			b.Panes = append(b.Panes, dc.WindowRow{ID: name, DisplayName: name, Workspace: i/3 + 1})
		}
	})
	r.a.Open(phone.Route{Machine: "devbox", Session: "workshop", Window: "term-6", Title: "term-6"}, true)
	r.until("workspace list", func() bool { return r.named("Workspace 4") })
	r.settle()
	r.Resize(768, 1024)
	r.settle()
	title := r.box("Other terminals, workshop")
	if title.W < 152 {
		t.Errorf("too little room for eight letters and the arrow in %v", title)
	}
	tab, ok := r.AccessByRole(ui.RoleTab, "Workspace 3")
	if b := tab.UnclippedBounds; !ok || !tab.Selected || tab.Offscreen || b.X < title.X+title.W || b.X+b.W > r.box("Saved commands").X {
		t.Errorf("workspace at %v, title at %v", b, title)
	}
}
