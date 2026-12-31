package phone_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func inside(x, y ui.Rect) bool {
	cx, cy := x.X+x.W/2, x.Y+x.H/2
	return cx >= y.X && cx <= y.X+y.W && cy >= y.Y && cy <= y.Y+y.H
}

func (r *rig) readOnce(where string, roles ...ui.AccessRole) {
	r.t.Helper()
	all := r.AccessAll()
	for i, a := range all {
		if a.Name == "" || !slices.Contains(roles, a.Role) {
			continue
		}
		for j, b := range all {
			if i != j && b.Name != "" && b.Role != ui.RoleGroup && b.UnclippedBounds.H <= a.UnclippedBounds.H && strings.Contains(a.Name, b.Name) && inside(b.UnclippedBounds, a.UnclippedBounds) {
				r.t.Errorf("%s: %q reads again as a part of %q", where, b.Name, a.Name)
			}
		}
	}
}

// TestAHeadingReadsOnce: a screen reader gets the name of a section as a heading, with
// its count, and not a second time as a text.
func TestAHeadingReadsOnce(t *testing.T) {
	for _, d := range devices {
		r := open(t, d)
		r.readOnce(d.name+" Home", ui.RoleHeading)
		if h, ok := r.AccessByRole(ui.RoleHeading, "At work"); !ok || h.Name != "At work" {
			t.Errorf("%s: no heading At work: %q", d.name, r.Texts())
		}
		r.settings()
		r.readOnce(d.name+" Settings", ui.RoleHeading)
		for _, page := range []string{"Add a machine", "Board", "Files", "Notifications"} {
			r.a.SetTab(phone.TabMore)
			r.settle()
			for i := 0; i < 3 && !r.HasText("Work"); i++ {
				r.tap("Back")
				r.settle()
			}
			r.readOnce(d.name+" More", ui.RoleHeading)
			r.ClickAt(mid(r.starts(page).Bounds))
			r.settle()
			r.readOnce(d.name+" "+page, ui.RoleHeading)
		}
	}
}

// TestABlockOfAConversationReadsAsOne: a screen reader gets a helper, a change and the
// output of a command as one element each: who it is, what it does and how long, or the
// file and its lines. The actions stay buttons with names of their own.
func TestABlockOfAConversationReadsAsOne(t *testing.T) {
	r := open(t, devices[0], func(b *phonetest.Backend) {
		talk := phonetest.OpenTalk()
		edit := talk[1]
		edit.ID, edit.ToolID, edit.Status, edit.Target = "live", "live", transcriptview.StatusRunning, "api/refund.go"
		b.Talks["w4"] = appui.Page{Entries: append(talk, edit), Cursor: "c1"}
		m := &b.Machines[0]
		m.State.Agents[2].State = dc.AgentWorking
		m.State.Items = nil
		m.State.Inbox = appui.BuildInbox(m.State.Agents, nil)
		b.AddHelpers()
	})
	m := &r.b.Machines[0]
	r.a.OpenAlert(phone.Row{Machine: m.Name, Agent: &m.State.Agents[2], State: m.State.Agents[2].State})
	r.until("the conversation and its helpers", func() bool {
		return r.named("Changing pay.go, 1 line added, 1 line removed, for 20 minutes") &&
			slices.ContainsFunc(r.AccessAll(), func(v ui.AccessInfo) bool { return strings.HasPrefix(v.Name, "1 needs you, ") })
	})
	r.settle()
	r.readOnce("conversation", ui.RoleListItem, ui.RoleText, ui.RoleHeading)
	reads := func(role ui.AccessRole, names ...string) {
		t.Helper()
		for _, name := range names {
			n := 0
			for _, a := range r.AccessAll() {
				if a.Name == name && a.Role == role {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%q reads %d times", name, n)
			}
		}
	}
	reads(ui.RoleText, "Changing pay.go, 1 line added, 1 line removed, for 20 minutes")
	r.ClickAt(mid(r.starts("1 needs you, ").Bounds))
	r.settle()
	r.readOnce("helpers", ui.RoleListItem, ui.RoleText, ui.RoleHeading)
	reads(ui.RoleText, "docs, Changing flags.md, for 1 minute")
	reads(ui.RoleButton, "tests, Running parser tests, for less than a minute", "Stop tests", "review, Waiting for you", "Answer review")
	r.tap("Close")
	r.Scroll(ui.Point{X: 200, Y: 400}, 0, -5000)
	r.settle()
	r.tap("Changed pay.go, +1 -1")
	r.tap("Ran go build ./payments, Failed, payments/pay.go:31:9: undefined: store")
	r.readOnce("open steps", ui.RoleListItem, ui.RoleText, ui.RoleHeading)
	reads(ui.RoleText, "Change in pay.go, 1 line added, 1 line removed", "$ go build ./payments payments/pay.go:31:9: undefined: store payments/pay.go:44:2: too many return values")
	reads(ui.RoleButton, "Review")
	if _, twice := r.AccessNamed("payments/pay.go"); twice {
		t.Error("the file of a change reads a second time")
	}
}
