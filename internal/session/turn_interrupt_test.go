package session

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

func TestManifestStopMatrix(t *testing.T) {
	reg, errs := harness.Load()
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	const esc = "\x1b"
	const ctrlC = "\x03"
	keys := map[string]string{
		"aider": "", "amp": esc, "antigravity": esc, "claude-code": esc, "cline": esc, "codex": esc, "copilot": esc,
		"crush": "", "cursor-agent": ctrlC, "devin": esc, "droid": esc, "gemini-cli": esc, "goose": ctrlC, "grok": "",
		"hermes": ctrlC, "kilo": esc, "kimi": "", "kiro": "", "letta": esc, "maki": "", "omh": "", "omp": "",
		"opencode": esc, "pi": esc, "qoder": esc, "qwen": esc, "rovo": "", "vibe": esc,
	}
	if len(keys) != len(reg.IDs()) {
		t.Fatalf("expected %d manifests, got %v", len(keys), reg.IDs())
	}
	for _, id := range reg.IDs() {
		key, ok := keys[id]
		if !ok {
			t.Fatalf("missing case for %s", id)
		}
		again := map[string]string{"opencode": "esc again to interrupt", "copilot": "esc again to cancel"}[id]
		working := key
		if again != "" {
			working += key
		}
		insert := working
		if id == "claude-code" {
			insert += key
		}
		for _, tc := range []struct {
			name             string
			reported, screen AgentState
			footer, want     string
		}{
			{"working", AgentStateWorking, AgentStateWorking, "", working},
			{"idle", AgentStateIdle, AgentStateIdle, "", ""},
			{"stale report", AgentStateWorking, AgentStateIdle, "", ""},
			{"question", AgentStateNeedsInput, AgentStateNeedsInput, "", ""},
			{"new question", AgentStateWorking, AgentStateNeedsInput, "", ""},
			{"vim insert", AgentStateWorking, AgentStateWorking, "-- INSERT --", insert},
			{"vim normal", AgentStateWorking, AgentStateWorking, "-- NORMAL --", working},
		} {
			t.Run(id+"/"+tc.name, func(t *testing.T) {
				var got string
				footer := tc.footer
				read := func() interruptStep { return planInterrupt(reg, id, tc.reported, tc.screen, footer) }
				before := WindowState{ID: "pane", AgentHarness: id, AgentState: tc.reported}
				sess := &Session{state: &SessionState{Windows: []WindowState{before}}}
				follow, ve := interruptSequence(read, func(step interruptStep) *verbError {
					got += step.key
					if got == tc.want {
						sess.state.Windows[0].AgentState = AgentStateIdle
					}
					return nil
				})
				if tc.want == "" {
					if ve == nil || ve.Code != ErrVerbAgentBlocked || got != "" {
						t.Fatalf("expected refusal without input, got keys %q and %v", got, ve)
					}
					return
				}
				if ve != nil || got != key {
					t.Fatalf("first press: got %q, %v", got, ve)
				}
				if follow != nil {
					if err := follow(); err != nil || got != key {
						t.Fatal("a second key went to the old screen")
					}
					footer = "-- NORMAL -- " + again
				}
				if id != "codex" {
					d := &Daemon{ctx: t.Context()}
					if err := d.waitForTurnEnd(sess, &PTY{}, before, 0, "", 0, terminalStop{follow: follow}); err != nil {
						t.Fatalf("expected a confirmed stop, got %v", err)
					}
				}
				if got != tc.want {
					t.Fatalf("got %q, want %q", got, tc.want)
				}
			})
		}
	}
}

func TestStopChecksTheScreenBeforeAnotherKey(t *testing.T) {
	reg, _ := harness.Load()
	for _, state := range []AgentState{AgentStateIdle, AgentStateNeedsInput, AgentStateUnknown} {
		for _, id := range []string{"claude-code", "opencode"} {
			screen := AgentStateWorking
			footer := "-- INSERT --"
			got := ""
			read := func() interruptStep { return planInterrupt(reg, id, AgentStateWorking, screen, footer) }
			follow, err := interruptSequence(read, func(s interruptStep) *verbError { got += s.key; return nil })
			if err != nil || follow == nil {
				t.Fatalf("%s: %v", id, err)
			}
			screen, footer = state, "esc again to interrupt"
			if ve := follow(); ve != nil {
				t.Fatal(ve)
			}
			screen = AgentStateWorking
			if ve := follow(); ve != nil || got != "\x1b" {
				t.Fatalf("%s: keys %q after %v", id, got, state)
			}
		}
	}
}

func TestStopTurnDuringModeChange(t *testing.T) {
	const box = "\r\n" + proofBox + "\r\n❯ \r\n" + proofBox + "\r\n"
	const working = "✻ Thinking… (3s · ↓ 23 tokens)" + box
	const insert = working + "  -- INSERT -- ⏵⏵ auto mode on"
	const normal = working + "  ⏵⏵ auto mode on · esc to interrupt"
	for _, tc := range []struct {
		name, exe, id, first, after, want string
		next                              bool
	}{
		{"leave insert", "claude", "claude-code", insert, normal, "\x1b\x1b", false},
		{"queued correction", "claude", "claude-code", strings.Replace(normal, "❯ ", "❯\u00a0\x1b[7mP\x1b[27;2mress up to edit queued messages\x1b[m", 1), normal, "\x1b", false},
		{"already normal", "claude", "claude-code", normal, normal, "\x1b", false},
		{"turn ends on first press", "claude", "claude-code", insert, box + "  ? for shortcuts", "\x1b", false},
		{"next turn starts", "claude", "claude-code", insert, normal, "\x1b", true},
		{"second press requested", "opencode", "opencode", "  ■■■■■⬝⬝⬝ esc interrupt", "  ⬝⬝⬝⬝⬝⬝⬝⬝ esc again to interrupt", "\x1b\x1b", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := recordedAgent(t, tc.exe)
			report := func(state AgentState) {
				if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: state, Source: AgentSourceReport, Harness: tc.id}); err != nil {
					t.Fatal(err)
				}
			}
			report(AgentStateWorking)
			paintPane(t, p.pty, tc.first)
			args := mustJSON(map[string]any{"session": "proof", "window": p.window})
			type reply struct {
				value any
				err   *verbError
			}
			done := make(chan reply, 1)
			go func() { v, e := p.d.verbStopTurn(&connState{}, args); done <- reply{v, e} }()
			eventually(t, "first Escape", time.Second, func() bool { return p.received() == "\x1b" })
			if tc.next {
				report(AgentStateIdle)
				report(AgentStateWorking)
			}
			paintPane(t, p.pty, tc.after)
			if len(tc.want) == 2 {
				eventually(t, "second Escape", time.Second, func() bool { return p.received() == tc.want })
			}
			if !tc.next {
				report(AgentStateIdle)
			}
			select {
			case r := <-done:
				if r.err != nil || r.value.(map[string]any)["status"] != "stopped" {
					t.Fatalf("result %v, error %v", r.value, r.err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the command waited for a later turn")
			}
			if !tc.next {
				if _, err := p.d.verbStopTurn(&connState{}, args); err == nil {
					t.Fatal("a second stop reached an idle pane")
				}
			}
			if got := p.received(); got != tc.want {
				t.Fatalf("keys = %q, want %q", got, tc.want)
			}
		})
	}
}
