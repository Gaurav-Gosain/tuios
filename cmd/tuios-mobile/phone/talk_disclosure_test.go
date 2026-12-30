package phone_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestFailedToolOpensInPlace(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		r := openBilling(t, thePhone, 1, func(b *phonetest.Backend) {
			b.Talks["w4"] = appui.Page{Entries: phonetest.NowTalk(), Cursor: "c1"}
		})
		r.SetReduceMotion(reduce)
		r.until("failed tool", func() bool { return r.HasText("Ran the tests") })
		tool := r.starts("Ran the tests, ")
		if h := tool.Bounds.H; h < 44 || h > 48 {
			t.Fatalf("collapsed tool height is %g", h)
		}
		const first = "refund_test.go:41: got nil, want store"
		if !r.HasText(first) {
			t.Fatal("the first diagnostic is missing before opening")
		}
		const detail = "refund_test.go:58: got nil, want store"
		if tool.Expanded || r.HasText(detail) {
			t.Fatal("the output is open before the first tap")
		}
		for range 3 {
			if err := r.Click(tool.Name); err != nil {
				t.Fatal(err)
			}
			r.Advance(48 * time.Millisecond)
		}
		r.settle()
		if !r.starts("Ran the tests, ").Expanded || !r.HasText(detail) {
			t.Fatal("the error is missing from the open tool")
		}
		if b := r.starts("Ran the tests, ").Bounds; b.Y != tool.Bounds.Y {
			t.Fatalf("tool moved from %v to %v", tool.Bounds, b)
		}
		r.tap(tool.Name)
		if r.starts("Ran the tests, ").Expanded || r.HasText(detail) {
			t.Fatal("the extra output still shows after closing")
		}
		if !r.HasText(first) {
			t.Fatal("the first diagnostic is missing after closing")
		}
	}
}

func changeAtEnd(t *testing.T) *rig {
	t.Helper()
	r := open(t, thePhone)
	m := &r.b.Machines[0]
	agent := &m.State.Agents[3]
	r.a.OpenAlert(phone.Row{Machine: m.Name, Agent: agent, State: agent.State})
	r.until("changed files", func() bool {
		return r.HasText("Do it. Keep the skew at 30 seconds.")
	})
	point := ui.Point{X: 200, Y: 420}
	r.Scroll(point, 0, -5000)
	r.settle()
	press := func(name string) {
		t.Helper()
		if err := r.Click(name); err != nil {
			t.Fatal(err)
		}
		r.settle()
	}
	press(r.starts("Worked").Name)
	r.Scroll(point, 0, 5000)
	r.settle()
	for _, action := range r.AccessAll() {
		if strings.HasPrefix(action.Name, "Worked") && strings.Contains(action.Name, "2 files") && action.Role == ui.RoleButton {
			press(action.Name)
			break
		}
	}
	return r
}

func TestChangedFileOpensAboveLatest(t *testing.T) {
	r := changeAtEnd(t)
	check := func(rect ui.Rect) {
		t.Helper()
		latest, ok := r.AccessNamed("Jump to the latest message")
		if !ok || rect.H <= 0 || rect.Y+rect.H > latest.Bounds.Y {
			t.Fatalf("content %v overlaps Latest %v", rect, latest.Bounds)
		}
	}
	file := r.starts("Changed token.go")
	check(file.Bounds)
	if err := r.Click(file.Name); err != nil {
		t.Fatal(err)
	}
	r.settle()
	check(r.starts("Changed token.go").Bounds)
	first, ok := r.Find("// Stale reports whether the token needs a refresh.")
	if !ok {
		t.Fatal("the first line of the change is missing")
	}
	check(first)
}

func TestReviewPreservesTheOpenChange(t *testing.T) {
	r := changeAtEnd(t)
	const file = "internal/auth/token.go"
	const line = "// Stale reports whether the token needs a refresh."
	r.tap(r.starts("Changed token.go").Name)
	r.Scroll(ui.Point{X: 180, Y: 425}, 0, 260)
	r.settle()
	first, ok := r.Find(line)
	if !ok {
		t.Fatal("the change is missing")
	}
	view, present := r.AccessNamed("Review")
	if !present || view.Description != file || view.Bounds.H < 44 {
		t.Fatalf("Review describes %q at %v", view.Description, view.Bounds)
	}
	r.tap("Review")
	check := func(width float32) {
		t.Helper()
		name, ok := r.Find(file)
		if !ok || name.H > 90 || name.H <= 0 {
			t.Fatalf("the path takes more than two lines: %v", name)
		}
		changes, ok := r.AccessNamed("Changes")
		if !ok || changes.Description != file || changes.Bounds.H < 44 || changes.Bounds.X+changes.Bounds.W > width {
			t.Fatalf("Changes describes %q at %v", changes.Description, changes.Bounds)
		}
	}
	check(thePhone.w)
	r.tap("Changes")
	r.until("the review page", func() bool { return r.HasText("Changes") })
	r.tap("Back")
	r.tap("Back")
	now, ok := r.Find(line)
	if !ok || now != first || !r.starts("Changed token.go").Expanded {
		t.Fatalf("the open change moved from %v to %v", first, now)
	}
	r.tap("Review")
	r.Resize(360, 780)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	check(360)
}
