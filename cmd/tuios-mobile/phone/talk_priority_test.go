package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func TestHelperSummaryShowsThePriority(t *testing.T) {
	for _, tc := range []struct {
		phone   device
		scale   float32
		waiting string
	}{
		{thePhone, 1, "2 waiting"},
		{thePhone, 1.3, "2 waiting"},
		{device{"small", 320, 568, 20, 0, 0, 0}, 2, "2"},
	} {
		r := openBilling(t, tc.phone, tc.scale, func(b *phonetest.Backend) { b.AddCrew(15) })
		r.until("the helper summary", func() bool { return r.named(crewLine(15, true)) })
		summary, _ := r.AccessNamed(crewLine(15, true))
		if summary.Bounds.H < 44 || summary.Bounds.H > 48*tc.scale || summary.Description != "2 helpers wait for your answer" {
			t.Fatalf("the helper summary at %g reads %q at %v", tc.scale, summary.Description, summary.Bounds)
		}
		count, ok := r.Find("15 helpers")
		if !ok || count.W <= 0 {
			t.Fatalf("the helper count is missing at %g", tc.scale)
		}
		waiting, ok := r.Find(tc.waiting)
		if !ok || waiting.X < count.X+count.W || waiting.X+waiting.W > tc.phone.w || waiting.Y >= count.Y+count.H || waiting.Y+waiting.H <= count.Y {
			t.Fatalf("the count %v and the waiting helpers %v do not share a line at %g", count, waiting, tc.scale)
		}
		if tc.scale == 1 && !r.HasText("11 at work") {
			t.Fatal("the count of active helpers is missing")
		}
	}
}

func TestToolAndHelperEdges(t *testing.T) {
	r := openBilling(t, thePhone, 1, func(b *phonetest.Backend) { b.AddCrew(15) })
	r.until("the final tool and helper summary", func() bool {
		return r.named(crewLine(15, true)) && r.HasText("Built the project")
	})
	r.settle()
	const why = "internal/api/checkout.go:18:2: undefined: billing.Invoice"
	if !r.HasText(why) {
		t.Fatalf("missing diagnostic %q in %q", why, r.Texts())
	}
	tool := r.starts("Built the project, ")
	running := r.starts("Running go test")
	helpers, _ := r.AccessNamed(crewLine(15, true))
	prompt := r.starts("invoice-schema-2 asks a question")
	for _, n := range []ui.AccessInfo{tool, running, helpers, prompt} {
		if n.Bounds.X != 20 || n.Bounds.X+n.Bounds.W != thePhone.w-20 {
			t.Errorf("%s has the wrong edges at %v", n.Name, n.Bounds)
		}
	}
	for i, pair := range [][2]ui.Rect{{running.Bounds, helpers.Bounds}, {helpers.Bounds, prompt.Bounds}} {
		if gap := pair[1].Y - pair[0].Y - pair[0].H; gap < 11.5 || gap > 12.5 {
			t.Errorf("gap %d is %g points between %v and %v", i, gap, pair[0], pair[1])
		}
	}
}
