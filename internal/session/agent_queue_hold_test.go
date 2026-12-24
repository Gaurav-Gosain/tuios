package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestAHeldQueueSaysWhyAndEnds: a queued prompt that waits for the prompt box
// names the reason in list-queued, asks the person after ten minutes, and is
// typed when the box is back. The wait ends with the agent too.
//
// Negative control: with waitsFor cut from deliverQueued, no reason is listed.
func TestAHeldQueueSaysWhyAndEnds(t *testing.T) {
	const start = "stty raw -echo\nprintf '\\033[?2004h'\n"
	const typed, ended = true, false
	for _, tc := range []struct {
		name, first, why string
		rows             int
		taken            bool
	}{
		{"menu closed", start + proofClaudeBox + queueClaudeModal, mailHeldScreen, 24, typed},
		{"box never drawn", start, mailHeldBox, 24, typed},
		{"pane grown", start, mailHeldSmall, 5, typed},
		{"agent ended", start + proofClaudeBox + queueClaudeModal, mailHeldScreen, 24, ended},
	} {
		t.Run(tc.name, func(t *testing.T) {
			back := filepath.Join(t.TempDir(), "back")
			then := proofClaudeBox
			if tc.taken == ended {
				then = "kill $$\n"
			}
			d, sess, c, b, pty, got := startQueueClaudeStandIn(t, tc.first+
				"(while [ ! -e "+back+" ] || [ \"$(stty size < /dev/tty | cut -d' ' -f1)\" -lt 8 ]; do sleep 0.02; done\n"+then+") &\ncat > \"$out\"\n")
			if err := pty.Resize(80, tc.rows); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the box is missing", 5*time.Second, func() bool { return queueHeldBy(d, sess, b) == tc.why })
			result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "held-prompt"}))
			eventually(t, "list-queued says why", 5*time.Second, func() bool {
				e := queuedEntries(t, c, b)
				return len(e) == 1 && e[0]["waits"] == tc.why
			})
			if asked := heldQuestions(d, b); asked != 0 {
				t.Errorf("%d questions at once, want none before ten minutes", asked)
			}
			d.queue.mu.Lock()
			d.queue.panes[b].entries[0].waitAt = time.Now().Add(-queueDraftSurface)
			d.queue.mu.Unlock()
			eventually(t, "the Inbox asks the person", 5*time.Second, func() bool { return heldQuestions(d, b) == 1 })
			if data, _ := os.ReadFile(got); len(data) != 0 {
				t.Fatalf("the agent got %q while the box was missing", data)
			}

			if err := os.WriteFile(back, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := pty.Resize(80, 24); err != nil {
				t.Fatal(err)
			}
			if tc.taken == typed {
				eventually(t, "the prompt is typed", 5*time.Second, func() bool {
					data, _ := os.ReadFile(got)
					return strings.Contains(string(data), "held-prompt") && strings.HasSuffix(string(data), "\r")
				})
			}
			eventually(t, "the question closes", 10*time.Second, func() bool { return heldQuestions(d, b) == 0 })
			if tc.taken == ended {
				eventually(t, "the wait ends", 10*time.Second, func() bool {
					e := queuedEntries(t, c, b)
					return len(e) == 0 || e[0]["state"] != queueWaiting && e[0]["waits"] == nil
				})
			}
		})
	}
}

func heldQuestions(d *Daemon, window string) (n int) {
	d.attention.mu.Lock()
	defer d.attention.mu.Unlock()
	for _, it := range d.attention.items {
		if it.Window == window && strings.HasPrefix(it.Summary, queueHeldPrefix) {
			n++
		}
	}
	return n
}

// TestQueueWaitsAtAMenuOfAnAgentInTmux: tuios sees tmux in front and not the
// agent. Once the pane has shown the prompt box, a screen without it is a menu.
//
// Negative control: with the hasSeenBox line cut from agentInput, the menu
// gets the text and Enter.
func TestQueueWaitsAtAMenuOfAnAgentInTmux(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s := makeSessionWithWindow(t, d, "tmux")
	id := s.GetState().Windows[0].ID
	pty := s.GetPTY(ptyIDOfWindow(t, s, id))
	runInPane(t, d, s, id, "exec sleep 600")
	eventually(t, "the program is in front", 5*time.Second, func() bool {
		info, ok := d.foregroundResolver(s)(ptyIDOfWindow(t, s, id))
		return ok && len(info.argv) > 0 && strings.Contains(info.argv[0], "sleep")
	})
	if _, ok, err := s.ApplyAgentReport(id, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: "claude-code"}); err != nil || !ok {
		t.Fatalf("report: %v, %v", ok, err)
	}
	const menu = "\x1b[2J\x1b[HSettings\r\n  Theme: dark\r\n"
	paintPane(t, pty, menu)
	if why := queueHeldBy(d, s, id); why != "" {
		t.Errorf("a pane that never showed a box is held because %q", why)
	}
	paintPane(t, pty, "\x1b[2J\x1b[H"+proofBox+"\r\n❯\r\n"+proofBox)
	why, proof := d.agentInput(s, id, inputQueued)
	if why != "" {
		t.Fatalf("an empty box is held because %q", why)
	}
	paintPane(t, pty, menu)
	if d.mailProofLost(s, id, proof) == "" {
		t.Error("Enter goes into the menu")
	}
	if why := queueHeldBy(d, s, id); why != mailHeldBox {
		t.Errorf("at the menu: %q, want %q", why, mailHeldBox)
	}
}
