package session

import (
	"testing"
	"time"
)

const (
	crushReady   = " │ the prompt\r\n\r\n   > Ready...\r\n :::\r\n :::\r\n\r\n  ▼ NORMAL   tab focus chat • shift+tab mode • / or ctrl+p commands …"
	crushWorking = " │ the prompt\r\n\r\n   > Working...\r\n :::\r\n :::\r\n\r\n  ▼ NORMAL   esc cancel • tab focus chat • shift+tab mode …"
	crushDraft   = " │ the prompt\r\n\r\n   > half a thought\r\n :::\r\n :::\r\n\r\n  ▼ NORMAL   tab focus chat • shift+tab mode …"
)

// TestCrushWorkThatArrivesAfterItsEnd: Crush sends the report of a turn that
// began after the report of its end, and then nothing about the next turn. The
// screens are from Crush 1.1.0. Before, such a pane read as working for good.
func TestCrushWorkThatArrivesAfterItsEnd(t *testing.T) {
	old := crushChecks
	crushChecks = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}
	t.Cleanup(func() { crushChecks = old })
	f := newHerdrFixture(t)
	agentInPane(t, f.d, f.sess, f.a, "crush", "stty raw -echo\nsleep 60\n")
	pty := f.sess.GetPTY(ptyIDOfWindow(t, f.sess, f.a))
	reg := f.d.agentMatcher.registry
	look := func(screen string) {
		paintPane(t, pty, screen)
		f.sess.scanPaneForAgent(pty.ID, reg)
	}
	seq := uint64(0)
	report := func(state string) {
		seq++
		if e := f.report(t, f.a, state, "", "s", seq); e != "" {
			t.Fatal(e)
		}
	}
	stays := func(why string) {
		t.Helper()
		if waitForAgentState(t, f.sess, f.a, AgentStateDone, 400*time.Millisecond) {
			t.Fatalf("Crush reads as done %s", why)
		}
	}

	paintPane(t, pty, crushWorking)
	report("idle")
	report("working")
	stays("while it works")
	look(crushReady)
	f.wantState(t, f.a, AgentStateWorking, "an empty box without a late report")

	paintPane(t, pty, crushDraft)
	report("idle")
	report("working")
	stays("with a draft in its box")

	paintPane(t, pty, crushReady)
	report("idle")
	report("working")
	if !waitForAgentState(t, f.sess, f.a, AgentStateDone, 2*time.Second) {
		t.Fatal("Crush still reads as working at its empty box")
	}

	look(crushWorking)
	f.wantState(t, f.a, AgentStateWorking, "the next turn, which Crush does not report")
	look(crushReady)
	f.wantState(t, f.a, AgentStateDone, "the end of that turn")

	report("idle")
	look(crushWorking)
	if got := agentStateOf(t, f.sess, f.a); got == AgentStateWorking {
		t.Error("the screen still decides after Crush reported again")
	}
}
