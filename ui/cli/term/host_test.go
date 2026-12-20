package term

import (
	"context"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/agent"
	"tuios.dev/ui/token"
)

// TestRunLetsAnAgentLinkSeeItsFrame: an agent.Link posts its event through
// Host.Send and waits for a frame that followed it. Run must record the
// event's agent number in Frame.Seen, or every snapshot times out.
func TestRunLetsAnAgentLinkSeeItsFrame(t *testing.T) {
	th := token.MustDerive(token.Seeds{Accent: token.Hex("#bb9af7")}).Fit(token.TrueColor)
	h := &Host{Frame: ui.NewFrame(20, 4, th), enc: cell.NewEncoder(cell.DefaultCaps),
		events: make(chan uv.Event), posted: make(chan ui.Event, 8), top: 0}
	link := &agent.Link{Post: h.Send, Timeout: 2 * time.Second}
	done := make(chan error, 1)
	go func() {
		done <- h.Run(func(f *ui.Frame) {
			link.Begin(f)
			link.End(f)
		}, func(ev ui.Event) bool { return ev.Kind == ui.KeyEvent })
	}()
	tree, err := link.Snapshot(context.Background())
	h.Send(ui.Event{Kind: ui.KeyEvent})
	if runErr := <-done; runErr != nil {
		t.Fatalf("Run: %v", runErr)
	}
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if tree.Seq == 0 || tree.W != 20 {
		t.Fatalf("Snapshot gave tree seq %d width %d, want a frame after the posted event", tree.Seq, tree.W)
	}
}
