package session

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestACardIsHeldToTheBoardAndToItsWriter adds a card on a board in auto mode
// and reads what tuios starts for it. A card that no agent can work in the mode
// of the board is blocked with the reason, and the board goes on.
//
// Negative control: without the limits in autoStart, the first card starts codex
// in its default mode, which edits files.
func TestACardIsHeldToTheBoardAndToItsWriter(t *testing.T) {
	readOnly, plan := "--sandbox read-only", "--permission-mode plan"
	for _, tc := range []struct {
		name, mode, card string
		writer           []string
		starts, in       string
		opener           bool
	}{
		{name: "codex on a claude board that plans", mode: "plan", card: "codex", starts: "codex", in: readOnly},
		{name: "claude by its own name on a board that plans", mode: "plan", card: "claude-code", starts: "claude-code", in: plan},
		{name: "gemini has no narrow mode", mode: "plan", card: "gemini-cli"},
		{name: "no known modes", mode: "plan", card: "goose"},
		{name: "a wide board", mode: "bypassPermissions", card: "codex", starts: "codex"},
		{name: "the agent of the board", mode: "acceptEdits", starts: "claude-code", in: "--permission-mode acceptEdits"},
		{name: "a writer that plans on a wide board", mode: "bypassPermissions", card: "codex", writer: []string{"claude --permission-mode plan"}, starts: "codex", in: readOnly, opener: true},
		{name: "a writer that plans and the agent of the board", mode: "bypassPermissions", writer: []string{"claude --permission-mode plan"}, starts: "claude-code", in: plan, opener: true},
		{name: "a wide writer on a board that plans", mode: "plan", card: "codex", writer: []string{"claude --permission-mode bypassPermissions"}, starts: "codex", in: readOnly, opener: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", fakeAgentBin(t)+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Chdir(testutil.GitRepo(t))
			d, sp, sess, _ := childModeFixture(t)
			d.dispatchReady = 200 * time.Millisecond
			card := map[string]any{"session": "a", "title": "x"}
			if tc.card != "" {
				card["harness"] = tc.card
			}
			if tc.writer == nil {
				result(t, callP(dialVerb(t, sp), t, "add-task", card))
			} else {
				result(t, callUnder(t, sp, tc.writer, map[string]any{"verb": "add-task", "params": card})[0])
			}
			result(t, callP(dialVerb(t, sp), t, "set-task-dispatch", map[string]any{"session": "a", "action": "preset", "agent": "claude", "permission_mode": tc.mode}))
			var board string
			var preset DispatchPreset
			d.dispatch.mu.Lock()
			for k, b := range d.dispatch.f.Boards {
				board, preset, b.Mode = k, *b.Preset, DispatchAuto
			}
			d.dispatch.mu.Unlock()
			tk := sess.GetState().Tasks[0]
			d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
			done := make(chan struct{})
			go func() {
				defer close(done)
				d.autoStart(autoCard{sess: sess, board: board, id: tk.ID, title: "x", harness: tk.Harness, from: tk.From}, firstNonEmpty(tk.Harness, "claude"), preset, PlaceAnswer{})
			}()
			var pane *WindowState
			for end := time.Now().Add(20 * time.Second); pane == nil && time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
				for _, s := range d.manager.AllSessions() {
					for _, w := range s.GetState().Windows {
						if w.AgentStart != nil && s != sess {
							pane = &w
						}
					}
				}
				select {
				case <-done:
					end = time.Now()
				default:
				}
			}
			<-done
			tk = sess.GetState().Tasks[0]
			if tc.starts == "" {
				if pane != nil || tk.Blocked == nil || !strings.Contains(tk.Blocked.Reason, tc.card) || !strings.Contains(tk.Blocked.Reason, "the preset of the board") {
					t.Fatalf("the card is blocked as %+v, with the pane %+v", tk.Blocked, pane)
				}
				if n := len(d.manager.AllSessions()); n != 2 {
					t.Errorf("%d sessions are open, so the card left a worktree", n)
				}
				return
			}
			if pane == nil {
				t.Fatalf("nothing started, the card is %+v", tk)
			}
			if pane.AgentStart.Harness != tc.starts || pane.AgentStart.Mode != tc.in {
				t.Errorf("the board started %+v, want %s in %q", pane.AgentStart, tc.starts, tc.in)
			}
			if (pane.OpenerLimit != nil) != tc.opener {
				t.Errorf("the pane keeps the limit %+v of its opener, want one %v", pane.OpenerLimit, tc.opener)
			}
		})
	}
}

// TestACardKeepsTheModeAndTheRightsOfItsWriter: a card holds both what its
// writer may do and the mode that the writer ran in. When the person takes
// grants from the writer, the card loses them and its mode stays.
func TestACardKeepsTheModeAndTheRightsOfItsWriter(t *testing.T) {
	d, sp, sess, writer := childModeFixture(t)
	setGrantsAsPerson(t, d, writer, "read", "write", "mail", "task")
	result(t, callUnder(t, sp, []string{"claude --permission-mode plan"}, map[string]any{"verb": "add-task", "params": map[string]any{"session": "a", "title": "x"}})[0])
	card := func(when string, want Grants) {
		t.Helper()
		f := sess.GetState().Tasks[0].From
		if f == nil || f.Window != writer || f.most() != want {
			t.Fatalf("%s: the card keeps %+v, want %s of %s", when, f, want, writer)
		}
		if f.Limit == nil || f.Limit.Level != harness.PermissionReadOnly {
			t.Fatalf("%s: the card keeps the mode %+v of its writer", when, f.Limit)
		}
	}
	card("added", GrantRead|GrantWrite|GrantMail|GrantTask)
	setGrantsAsPerson(t, d, writer, "read")
	card("the writer lost grants", GrantRead)
}

// TestNoCardStartsWiderThanItsLimits goes through every harness, every preset of
// a claude board and every mode of a writer. A preset with no mode sets no
// limit for a card that names its own agent. What tuios starts is never wider
// than the lower of the two, and a card is refused only when its agent has no
// mode that narrow.
func TestNoCardStartsWiderThanItsLimits(t *testing.T) {
	d, _ := startTestDaemon(t)
	modes := map[string]harness.PermissionLevel{
		"plan": harness.PermissionReadOnly, "": harness.PermissionFull, "acceptEdits": harness.PermissionEdits,
		"auto": harness.PermissionAuto, "bypassPermissions": harness.PermissionFull,
	}
	ids := append(d.agentMatcher.registry.IDs(), "", "some-wrapper")
	if len(ids) < 20 {
		t.Fatalf("only %d harnesses", len(ids))
	}
	for _, id := range ids {
		for mode, board := range modes {
			for writer := harness.PermissionReadOnly - 1; writer <= harness.PermissionFull; writer++ {
				c, most := autoCard{harness: id}, board
				if writer >= harness.PermissionReadOnly {
					c.from = &TaskFrom{Limit: &AgentStart{Harness: "claude-code", Level: writer}}
					most = min(most, writer)
				}
				preset := DispatchPreset{Agent: "claude", PermissionMode: mode}
				agent := firstNonEmpty(id, "claude")
				_, holds := d.cardLimits(c, preset)
				got, args, refused := d.cardMode(c, agent, preset, holds)
				hid, argv, verr := d.presetArgv(agent, got)
				if verr != nil {
					t.Fatal(verr.Message)
				}
				argv = append(argv, args...)
				p, ranked := harness.PermissionOf(hid, argv, nil)
				start, _ := harness.PermissionOf(hid, argv[:1], nil)
				_, _, narrow := harness.PermissionArgs(hid, most)
				can := most == harness.PermissionFull || ranked && (start.Level <= most || narrow)
				switch {
				case refused != "" && can:
					t.Errorf("%s on a board in %q by a writer that %s is refused: %s", agent, mode, writer, refused)
				case refused == "" && !can:
					t.Errorf("%s on a board in %q by a writer that %s starts as %q", agent, mode, writer, argv)
				case refused == "" && ranked && p.Level > most:
					t.Errorf("%s starts as %q, which %s, and the limit is %s", agent, argv, p.Level, most)
				case refused == "" && id == "" && board <= most && got != mode:
					t.Errorf("the preset %q became %q with no reason", mode, got)
				}
			}
		}
	}
}
