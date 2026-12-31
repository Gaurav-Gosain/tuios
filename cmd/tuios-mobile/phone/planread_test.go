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

func TestPlanAfterCommand(t *testing.T) {
	cmd := heldBash("cmd", "go test ./...")
	cmd.Options = []string{"once", "always", "deny"}
	cmd.AlwaysScope = []string{"Bash(go test:*)"}
	r := askApp(t, 393, 852, cmd)
	r.openItem(cmd.ID)
	r.sees("each command that starts with go test")
	r.b.mu.Lock()
	r.b.approval = dc.Approval{Plan: strings.Repeat("Move the cache. Keep the old file for one release.\n\n", 24), PlanSHA: "p1"}
	r.b.mu.Unlock()
	plan := cmd
	plan.Kind, plan.RequestID, plan.Summary, plan.PlanSHA = dc.AttentionPlan, "plan", "Move the cache", "p1"
	plan.AlwaysScope = []string{"Mode accept edits, for this session"}
	r.items(plan)
	r.until("the new request", func() bool { return r.shows("Move the cache. Keep") })
	r.settle()
	if r.shows("go test") {
		t.Fatal("The command followed the plan.")
	}
	primary := r.at("Read more")
	sample := func(b ui.AccessInfo) int {
		p := r.Image().RGBAAt(int(b.Bounds.X+13), int(b.Bounds.Y+b.Bounds.H/2))
		return int(p.B) - int(p.G)
	}
	if primary.Disabled || sample(primary) < 20 {
		t.Error("Read more lacks the main color")
	}
	if !r.shows("without asking again in this session") {
		t.Error("The plan does not explain the edit permission.")
	}
	plan.RequestID = "mixed"
	plan.AlwaysScope = cmd.AlwaysScope
	r.items(plan)
	r.settle()
	r.until("the mixed request", func() bool { return r.shows("Move the cache. Keep") })
	r.sees("Move the cache. Keep")
	if r.shows("go test") {
		t.Error("A plan shows a command rule.")
	}
	r.answers()
}
