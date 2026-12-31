//go:build sim

package simworld

import (
	"testing"
	"time"
)

type board struct {
	*Machine
	sess string
}

func (b board) window(name string) string {
	b.w.T.Helper()
	return Str(b.Call("", "new-window", params{"session": b.sess, "name": name, "focus": false}), "window_id")
}

func (b board) state(win, state string) {
	b.w.T.Helper()
	b.Call("", "set-agent-state", params{"session": b.sess, "window": win, "state": state, "harness": "claude-code"})
}

func (b board) holders() map[string]string {
	b.w.T.Helper()
	out := map[string]string{}
	for _, c := range Rows(b.Call("", "list-tasks", params{"session": b.sess}), "tasks") {
		out[Str(c, "id")] = Str(c, "holder.window")
	}
	return out
}

func (b board) given(card, win, why string) {
	b.w.T.Helper()
	b.w.Until(why, 10*time.Second, func() (bool, string) {
		h := b.holders()
		return h[card] == win, Text(h)
	})
}

// TestPullDispatchOffersAgain is the world's version of the end to end test
// TestPullDispatchOffersAgainWhenTheSwitchesLift.
func TestPullDispatchOffersAgain(t *testing.T) {
	Run(t, func(w *World) {
		b := board{w.Machine(), "pull"}
		b.Call("", "new-session", params{"name": b.sess})
		a, z := b.window("agent-a"), b.window("agent-b")
		b.state(a, "working")
		b.state(z, "done")
		for _, card := range []string{"one", "two", "three", "four", "five"} {
			b.Call("", "add-task", params{"session": b.sess, "title": card, "prompt": "do " + card})
		}
		b.Call("", "claim-task", params{"session": b.sess, "id": "t1", "window": a})
		set := func(p params) {
			p["session"] = b.sess
			b.Call("", "set-task-dispatch", p)
		}
		held := func(win, why string) {
			t.Helper()
			for card, h := range b.holders() {
				if h == win {
					t.Fatalf("pane %s has %s while %s", win, card, why)
				}
			}
		}

		set(params{"action": "mode", "mode": "pull"})
		b.given("t2", z, "agent b at rest gets t2 when the board goes to pull")

		set(params{"action": "pause"})
		b.Call(a, "finish-task", params{"session": b.sess, "id": "t1"})
		b.state(a, "done")
		w.Sleep(time.Hour)
		held(a, "dispatch is paused")
		set(params{"action": "resume"})
		b.given("t3", a, "agent a gets t3 on resume")

		now := time.Now()
		set(params{"action": "quiet", "quiet": now.Add(-2*time.Minute).Format("15:04") + "-" + now.Add(3*time.Hour).Format("15:04")})
		b.Call(z, "finish-task", params{"session": b.sess, "id": "t2"})
		b.state(z, "done")
		w.Sleep(2*time.Hour + 50*time.Minute)
		held(z, "the quiet hours last")
		w.Sleep(11 * time.Minute)
		b.given("t4", z, "agent b gets t4 when the quiet hours end")
	})
}
