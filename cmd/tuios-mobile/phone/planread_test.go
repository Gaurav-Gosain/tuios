package phone

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestAPlanIsReadBeforeItGoes: while a part of a plan is under the buttons, the
// button that approves it shows that part, and sends nothing. Keep planning needs
// no reading.
func TestAPlanIsReadBeforeItGoes(t *testing.T) {
	plan := strings.Repeat("Move the cache to its own file, and keep the old one for one version.\n\n", 20)
	it := dc.AttentionItem{ID: "a1", Kind: dc.AttentionPlan, Session: "web", Window: "w1", Name: "reader", Harness: "claude-code", Summary: "Move the cache", RequestID: "r1", Options: []string{"once", "always", "deny"}}
	r := askApp(t, 320, 568)
	r.b.approval = dc.Approval{Plan: plan, PlanSHA: "p1"}
	r.items(it)
	r.openItem("a1")
	r.until("the plan does not show", func() bool { return r.shows("Move the cache to its own file") })
	r.settle()
	r.at("Read more")
	r.at("Keep planning")
	if _, ok := r.AccessNamed("Approve"); ok {
		t.Fatal("Approve is there before the end of the plan")
	}
	r.tap("Read more")
	r.answers()
	for range 60 {
		if _, ok := r.AccessNamed("Approve"); ok {
			break
		}
		if n, ok := r.AccessNamed("Read more"); ok && n.Bounds.H >= 44 {
			r.tap("Read more")
			continue
		}
		r.Scroll(ui.Point{X: 200, Y: 300}, 0, 80)
		r.settle()
	}
	r.answers()
	r.tap("Approve")
	r.until("the plan is not approved", func() bool { return len(r.b.sent()) == 1 })
}

// TestCodeOnAChangeIsReadable holds each color of code in the light theme to 4.5
// to 1 on a changed word.
func TestCodeOnAChangeIsReadable(t *testing.T) {
	for i, tok := range codeColors.Tokens {
		light, _, ok := tok.Color.Pair()
		if !ok {
			continue
		}
		sign := col(appui.Light.Ok)
		under := sign.Alpha(0.24).Over(sign.Alpha(0.13).Over(col(appui.Light.Ground)))
		if c := contrastOf(light, under); c < 4.5 {
			t.Errorf("color %d has %.2f to 1", i, c)
		}
	}
}
