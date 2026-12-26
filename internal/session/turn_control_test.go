package session

import (
	"strings"
	"testing"
	"time"
)

func TestRunningTurnControls(t *testing.T) {
	for _, verb := range []string{"stop-turn", "steer-agent"} {
		t.Run(verb, func(t *testing.T) {
			p := newMailPane(t, "codex", "codex", "stty raw -echo\nprintf '\\033[?2004h'\ncat >\"$out\"; :\n")
			if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "codex"}); err != nil {
				t.Fatal(err)
			}
			paintPane(t, p.pty, "• Working (2s • esc to interrupt)\r\n› \x1b[2mAsk Codex to do anything\x1b[0m\r\n  ? for shortcuts")
			c := dialVerb(t, p.d.manager.SocketPath())
			args := map[string]any{"session": "proof", "window": p.window}
			want := "\x1b"
			if verb == "steer-agent" {
				args["text"] = "change now"
				want = bracketedPasteStart + "change now" + bracketedPasteEnd + "\r"
			}
			ro := dialVerb(t, p.d.manager.SocketPath())
			restrict(t, ro, map[string]any{"scope": "all", "read_only": true})
			wantForbidden(t, verb, callP(ro, t, verb, args))
			if verb == "stop-turn" {
				go func() {
					for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
						if p.received() == "\x1b" {
							_, _, _ = p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: "codex"})
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
				}()
			}
			got := result(t, callP(c, t, verb, args))
			if verb == "stop-turn" && got["status"] != "stopped" {
				t.Error(got)
			}
			if got["window_id"] != p.window {
				t.Fatal(got)
			}
			eventually(t, "the running agent receives the request", time.Second, func() bool { return strings.Contains(p.received(), want) })
		})
	}
}

func TestTurnControlsProtectInput(t *testing.T) {
	p := newMailPane(t, "codex", "codex", "stty raw -echo\nprintf '\\033[?2004h'\ncat >\"$out\"; :\n")
	c := dialVerb(t, p.d.manager.SocketPath())
	for _, state := range []AgentState{AgentStateIdle, AgentStateWorking, AgentStateNeedsInput} {
		if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: state, Source: AgentSourceReport, Harness: "codex"}); err != nil {
			t.Fatal(err)
		}
		paintPane(t, p.pty, "› unfinished work\r\n  ? for shortcuts")
		for _, verb := range []string{"steer-agent", "stop-turn"} {
			args := map[string]any{"session": "proof", "window": p.window}
			if verb == "steer-agent" {
				args["text"] = "another task"
			}
			code := errCode(t, callP(c, t, verb, args))
			if code != ErrVerbAgentBlocked && code != ErrVerbNotReady {
				t.Errorf("state %v: %s answered %s", state, verb, code)
			}
		}
	}
	if got := p.received(); got != "" {
		t.Errorf("unexpected input %q", got)
	}
}

func TestTurnStopKeys(t *testing.T) {
	sess, w := bareSessionWithWindow(t)
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, w))
	for _, tc := range []struct{ harness, screen, want string }{
		{"unknown", "press Ctrl+C twice to exit", ""},
		{"unknown", "press Ctrl+C twice to interrupt", "\x03\x03"},
		{"unknown", "esc to interrupt", "\x1b"},
		{"claude-code", "Working", "\x1b"},
		{"codex", "Working", "\x1b"},
		{"pi", "Working", "\x1b"},
		{"opencode", "Working", "\x1b"},
	} {
		paintPane(t, pty, tc.screen)
		if got := string(turnStopKeys(pty, tc.harness)); got != tc.want {
			t.Errorf("%s %q: got %q", tc.harness, tc.screen, got)
		}
	}
}

func TestTurnRequestsStayWithinTheTokenSession(t *testing.T) {
	d, _, a1, a2, b1 := scopeFixture(t)
	pa := &paneAuth{sessionID: sidOf(d, "a"), window: a1}
	for _, verb := range []string{"stop-turn", "steer-agent"} {
		args := map[string]any{"session": "a", "window": a2}
		if verb == "steer-agent" {
			args["text"] = "one line"
		}
		if err := d.holdTokenParams(verb, pa, mustJSON(args)); err != nil {
			t.Errorf("%s within the session: %v", verb, err)
		}
		args["window"] = b1
		if err := d.holdTokenParams(verb, pa, mustJSON(args)); err == nil || err.Code != ErrVerbForbidden {
			t.Errorf("%s outside the session: %v", verb, err)
		}
	}
}
