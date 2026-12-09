package session

import (
	"testing"
	"time"
)

// TestApprovalHoldOutlivesAClientThatDrawsIt is a client such as guios, which
// draws a held approval on the pane itself. When the person turns to that
// pane there, the hook must keep waiting for the answer. A client that does
// not draw holds still ends the hold, so the harness asks in the pane.
func TestApprovalHoldOutlivesAClientThatDrawsIt(t *testing.T) {
	for _, draws := range []bool{false, true} {
		name := "a client that does not draw holds"
		if draws {
			name = "a client that draws holds"
		}
		t.Run(name, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			enableApprovals(t, d, 30*time.Second)
			sess, a, b := twoWindowSession(t, d, "work")
			st := sess.GetState()
			st.FocusedWindowID = b
			sess.UpdateState(st)
			c := dialVerb(t, sp)

			setAgentState(t, c, "work", a, "needs_input", "approval", "approve Edit: main.go")
			pending, _ := requestApproval(t, sp, "work", a)
			heldItem(t, c, a)

			vc, err := DialVerbClientAt(sp, "test")
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			t.Cleanup(func() { _ = vc.Close() })
			params := map[string]any{"session": "work", "window": a, "fit": true}
			if draws {
				params["draws_holds"] = true
			}
			ps, _, err := vc.OpenPaneStream(params)
			if err != nil {
				t.Fatalf("stream-pane: %v", err)
			}
			if err := ps.Shown(PaneFocused); err != nil {
				t.Fatalf("shown: %v", err)
			}

			if !draws {
				got := awaitResult(t, pending)
				if got["decision"] != "" || got["reason"] != approvalEndViewed {
					t.Fatalf("the hook got %v, want no decision and reason %s", got, approvalEndViewed)
				}
				return
			}
			select {
			case resp := <-pending:
				t.Fatalf("the hold ended when a client that draws it showed the pane: %v", resp)
			case <-time.After(time.Second * testDeadlineScale):
			}
			if _, held := d.attention.holdOn("work", a); !held {
				t.Fatal("the pane has no hold after a client that draws it showed the pane")
			}
		})
	}
}
