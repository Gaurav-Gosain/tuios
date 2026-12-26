package session

import (
	"strings"
	"testing"
	"time"
)

func TestStopWaitsForTheTurn(t *testing.T) {
	for _, tc := range []struct {
		name, screen string
		wantKeys     bool
	}{
		{"timeout", "• Working (2s • esc to interrupt)\r\n› \r\n  ? for shortcuts", true},
		{"idle screen", "› \r\n  ? for shortcuts", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMailPane(t, "codex", "codex", "stty raw -echo\nprintf '\\033[?2004h'\ncat >\"$out\"; :\n")
			if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "codex"}); err != nil {
				t.Fatal(err)
			}
			paintPane(t, p.pty, tc.screen)
			c := dialVerb(t, p.d.manager.SocketPath())
			started := time.Now()
			reply := callP(c, t, "stop-turn", map[string]any{"session": "proof", "window": p.window})
			if reply["error"] == nil {
				t.Errorf("unconfirmed success: %v", reply)
			}
			if tc.wantKeys {
				if time.Since(started) < time.Second || errCode(t, reply) != ErrVerbTimeout {
					t.Error("did not wait for the turn")
				}
				if p.received() != "\x1b" {
					t.Errorf("keys = %q", p.received())
				}
			} else if strings.Contains(p.received(), "\x1b") {
				t.Error("pressed Escape at an idle pane")
			}
		})
	}
}
