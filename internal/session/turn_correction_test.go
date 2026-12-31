package session

import (
	"strings"
	"testing"
	"time"
)

func TestCorrectionInWorkingBox(t *testing.T) {
	const text = "Use concrete examples"
	for _, tc := range []struct {
		name, margin, gap, model, footer string
		changed                          bool
	}{
		{"full", "  ", "  ", "Build · Local Local", "   ■■■⬝⬝⬝⬝⬝ esc interrupt   shift+tab agents  ctrl+p commands", false},
		{"compact", " ", " ", "Local", "  ⬝⬝⬝■■■■■ esc interrupt", false},
		{"changed", "  ", "  ", "Build · Local Local", "   ■■■⬝⬝⬝⬝⬝ esc interrupt   shift+tab agents  ctrl+p commands", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := recordedAgent(t, "opencode")
			p.d.pasteWaitOverride = time.Minute
			if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "opencode"}); err != nil {
				t.Fatal(err)
			}
			paint := func(line string) {
				bar := tc.margin + "┃"
				paintPane(t, p.pty, strings.Join([]string{bar, bar + tc.gap + line, bar, bar + tc.gap + tc.model, tc.margin + "╹" + strings.Repeat("▀", 37), tc.footer}, "\r\n"))
			}
			paint("")
			args := mustJSON(map[string]any{"session": "proof", "window": p.window, "text": text})
			done := make(chan *verbError, 1)
			go func() { _, err := p.d.verbSteerAgent(&connState{}, args); done <- err }()
			paste := bracketedPasteStart + text + bracketedPasteEnd
			eventually(t, "the correction reaches the box", 10*time.Second, func() bool { return p.received() == paste })
			echo := text
			if tc.changed {
				echo += " and my draft"
			}
			paint(echo)
			err := <-done
			if tc.changed {
				if err == nil || p.received() != paste {
					t.Fatalf("sent Enter for a changed draft: %q, %v", p.received(), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			eventually(t, "only the correction and Enter", 10*time.Second, func() bool { return p.received() == paste+"\r" })
		})
	}
}

// TestCorrectionInAnUnknownDrawing: a correction follows the rule of every
// prompt. A drawing that nobody knows gets its Enter. A dialog that shows
// nothing of the correction does not.
func TestCorrectionInAnUnknownDrawing(t *testing.T) {
	const text = "Use concrete examples"
	const footer = "   ■■■⬝⬝⬝⬝⬝ esc interrupt   shift+tab agents  ctrl+p commands"
	for _, tc := range []struct {
		name, after string
		submit      bool
	}{
		{"drawing", "+--------------------------+\r\n| >> " + text + " |\r\n+--------------------------+\r\n" + footer, true},
		{"dialog", "Allow the agent to run this command\r\n  >> allow <<   refuse\r\n" + footer, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := recordedAgent(t, "opencode")
			p.d.pasteWaitOverride = time.Minute
			if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "opencode"}); err != nil {
				t.Fatal(err)
			}
			paintPane(t, p.pty, strings.Join([]string{"  ┃", "  ┃", "  ┃", "  ┃  Build · Local Local", "  ╹" + strings.Repeat("▀", 37), footer}, "\r\n"))
			done := make(chan *verbError, 1)
			go func() {
				_, err := p.d.verbSteerAgent(&connState{}, mustJSON(map[string]any{"session": "proof", "window": p.window, "text": text}))
				done <- err
			}()
			paste := bracketedPasteStart + text + bracketedPasteEnd
			eventually(t, "the correction reaches the pane", 10*time.Second, func() bool { return p.received() == paste })
			paintPane(t, p.pty, tc.after)
			err := <-done
			if !tc.submit {
				if err == nil || p.received() != paste {
					t.Fatalf("Enter answers the dialog: %q, %v", p.received(), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			eventually(t, "the correction and Enter", 10*time.Second, func() bool { return p.received() == paste+"\r" })
		})
	}
}

func TestQueuedCorrectionAboveOpenCodeBox(t *testing.T) {
	p := recordedAgent(t, "opencode")
	const queued = "  ┃\r\n  ┃  Use concrete examples\r\n  ┃\r\n"
	const rest = "  ┃\r\n  ┃  Build · Local Local\r\n  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\r\n   ■■■⬝⬝⬝⬝⬝ esc interrupt    shift+tab agents  ctrl+p commands"
	for _, tc := range []struct {
		name, gap, text string
		draft           bool
	}{
		{"queued", "\r\n\r\n", "", false},
		{"draft below queue", "\r\n", "my work", true},
		{"trailing lines", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paintPane(t, p.pty, queued+tc.gap+"  ┃\r\n  ┃  "+tc.text+"\r\n"+rest)
			box := p.d.readMailBox(p.sess, p.window, p.pty, "opencode")
			if !box.Known || box.Draft != tc.draft {
				t.Fatalf("box %+v, want draft %v", box, tc.draft)
			}
		})
	}
}

func TestStopWhenTheQueuedCorrectionStarts(t *testing.T) {
	const box = "\r\n" + proofBox + "\r\n❯\u00a0\r\n" + proofBox + "\r\n  esc to interrupt"
	const working = "✻ Thinking… (3s · ↓ 23 tokens)" + box
	p := recordedAgent(t, "claude")
	if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
		t.Fatal(err)
	}
	const queued = "❯ correct this\r\n  ⎿  Queued · ctrl+enter to send now\r\n"
	const interrupted = "∷ Interrupted · What should Claude do instead?\r\n"
	paintPane(t, p.pty, interrupted+"❯ older prompt\r\n"+queued+working)
	args := mustJSON(map[string]any{"session": "proof", "window": p.window})
	done := make(chan *verbError, 1)
	go func() { _, ve := p.d.verbStopTurn(&connState{}, args); done <- ve }()
	eventually(t, "the first turn receives Escape", time.Second, func() bool { return p.received() == "\x1b" })
	paintPane(t, p.pty, interrupted+"❯ different prompt\r\n"+working)
	select {
	case err := <-done:
		t.Fatalf("accepted an unrelated turn: %v", err)
	case <-time.After(120 * time.Millisecond):
	}
	paintPane(t, p.pty, interrupted+"❯ correct this\r\n"+working)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("the next turn started but the stop is still waiting")
	}
	if got := p.received(); got != "\x1b" {
		t.Fatalf("input reached the next turn: %q", got)
	}
}
