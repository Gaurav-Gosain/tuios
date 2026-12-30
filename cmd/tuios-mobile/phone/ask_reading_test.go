package phone

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestLargeCommandPrecedesItsAnswers(t *testing.T) {
	const cmd = "go test ./internal/auth/... -run Refresh -count=1"
	r := askApp(t, 360, 780)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	it := heldBash("r1", cmd)
	it.Options = []string{"once", "always", "deny"}
	it.AlwaysScope = []string{"Bash(go test:*)"}
	r.b.approval = dc.Approval{Target: cmd}
	r.items(it)
	r.openItem("a1")
	r.until("the command", func() bool { return r.HasText(cmd) })
	r.settle()
	text, ok := r.Find(cmd)
	if !ok || text.Y < 0 || text.H < 42 || text.Y+text.H > 780 {
		t.Fatalf("the command is outside the page at %v", text)
	}
	allow := r.at("Allow once").Bounds
	if allow.Y < text.Y+text.H || allow.Y+allow.H > 780 {
		t.Fatalf("the answer at %v must follow the command at %v", allow, text)
	}
	r.answers()
}

func TestGroupedAnswersKeepTheirTargets(t *testing.T) {
	ask := dc.AttentionItem{ID: "h1", Kind: dc.AttentionAsk, RequestID: "q9", Session: "web", Window: "w1", Name: "reader", Harness: "claude-code", Summary: "Where do I run the tests?", Options: []string{"On this Mac", "On a test server"}}
	r := askApp(t, 393, 852, ask)
	r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1"}, false)
	r.settle()
	a, b := r.at(ask.Options[0]).Bounds, r.at(ask.Options[1]).Bounds
	if a.H < 52 || b.H < 52 || a.X != b.X || a.W != b.W || a.W < 320 || b.Y-a.Y-a.H != 1 {
		t.Fatalf("answer targets are %v and %v", a, b)
	}
	image := r.Image()
	x := int(a.X + a.W - 32)
	gap := image.RGBAAt(x, int(a.Y+a.H-2))
	if gap == image.RGBAAt(x, int(a.Center().Y)) || gap == image.RGBAAt(x, int(b.Center().Y)) || gap != image.RGBAAt(x, int(b.Y+1)) {
		t.Errorf("The two answers touch at %v and %v", a, b)
	}
	r.at("Later: reader")
	r.answers()
	r.tap(ask.Options[1])
	r.until("the second choice", func() bool { return len(r.b.sent()) > 0 })
	r.answers(answered{Kind: "ask", Request: "q9", Value: ask.Options[1]})
}
