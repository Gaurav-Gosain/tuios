//go:build sim

package simworld

import (
	"strings"
	"testing"
	"time"
)

type crew struct{ board }

func (c crew) news(pane string) []string {
	c.w.T.Helper()
	var out []string
	for _, m := range Rows(c.Call("", "read-agent-messages", params{"session": c.sess, "to": pane, "peek": true, "limit": 100}), "messages") {
		if Str(m, "from") == "tuios" {
			out = append(out, Str(m, "text"))
		}
	}
	return out
}

func (c crew) wantNews(pane string, n int, words ...string) {
	c.w.T.Helper()
	c.w.Until("news of "+strings.Join(words, " "), 10*time.Minute, func() (bool, string) {
		got := c.news(pane)
		if len(got) < n {
			return false, strings.Join(got, "\n--\n")
		}
		for _, word := range words {
			if !strings.Contains(got[n-1], word) {
				return false, strings.Join(got, "\n--\n")
			}
		}
		return true, ""
	})
	c.quietNews(pane, n)
}

func (c crew) quietNews(pane string, n int) {
	c.w.T.Helper()
	c.w.Sleep(time.Hour)
	if got := c.news(pane); len(got) != n {
		c.w.T.Fatalf("an hour later the lead has %d messages with news, want %d:\n%s", len(got), n, strings.Join(got, "\n--\n"))
	}
}

func (c crew) agent(sess, name, parent, program string) string {
	c.w.T.Helper()
	id := Str(c.Call("", "start-agent", params{"session": sess, "agent": program, "name": name, "parent": parent, "no_wait": true}), "window_id")
	c.Call("", "set-agent-state", params{"session": sess, "window": id, "state": "working", "harness": "claude-code"})
	return id
}

// TestNewsOfAnAgentThatEnds is the world's version of the end to end test with
// the same name.
func TestNewsOfAnAgentThatEnds(t *testing.T) {
	Run(t, func(w *World) {
		c := crew{board{w.Machine(), "crew"}}
		c.Call("", "new-session", params{"name": c.sess})
		lead := c.window("lead")
		c.state(lead, "idle")
		byLead, byPerson, leaves := c.agent(c.sess, "bylead", lead, "sh"), c.agent(c.sess, "byperson", lead, "sh"), c.agent(c.sess, "leaves", lead, "sh")
		c.agent("side", "aside", lead, "sleep 600000")
		c.agent("other", "gone", lead, "sleep 600000")

		c.Call(lead, "close-window", params{"session": c.sess, "window": byLead})
		c.Call(lead, "kill-session", params{"session": "other"})
		c.quietNews(lead, 0)

		c.Call("", "close-window", params{"session": c.sess, "window": byPerson})
		c.wantNews(lead, 1, "“byperson”", "ended: its pane closed.")
		c.Call("", "send-text", params{"session": c.sess, "window": leaves, "text": "exit\n"})
		c.wantNews(lead, 2, "“leaves”", "ended: ")
		c.Call("", "kill-session", params{"session": "side"})
		c.wantNews(lead, 3, "“aside” (-s side", "ended: its session closed.")
	})
}
