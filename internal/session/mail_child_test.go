package session

import (
	"strings"
	"testing"
	"time"
)

// TestHookGivesTheTextOfAnOwnChildOnly: a worker that holds only the mail
// grant may not type into its lead. Its text still reaches the lead in the
// lead's own hook, and only its: every other sender without the right to type
// leaves the plain notice, and so does mail that only says it is the child's.
func TestHookGivesTheTextOfAnOwnChildOnly(t *testing.T) {
	const marker = "child-text-marker"
	direct := func(change func(*AgentMessage)) func(t *testing.T, d *Daemon, sp, lead, child string) {
		return func(t *testing.T, d *Daemon, _, lead, child string) {
			m := AgentMessage{Kind: agentMsgDirect, To: lead, From: child, FromLabel: "worker", FromProven: true, Text: marker}
			change(&m)
			mustMail(t, d.agents, d.manager.GetSession("a").ID, m)
		}
	}
	verb := func(times int, text string) func(t *testing.T, d *Daemon, sp, lead, child string) {
		return func(t *testing.T, d *Daemon, sp, lead, child string) {
			d.setApprovalPeer(func(*connState) (bool, string) { return true, child })
			c := dialVerb(t, sp)
			for range times {
				if sent := result(t, callP(c, t, "send-agent-message", map[string]any{"session": "a", "to": lead, "text": text})); sent["from"] != child {
					t.Fatalf("sent as %v", sent["from"])
				}
			}
		}
	}
	link := func(d *Daemon, window string, by *PaneRef, agent bool) {
		_ = d.sessionHoldingWindow(window).mutateState(func(st *SessionState) error {
			for i := range st.Windows {
				if w := &st.Windows[i]; w.ID == window {
					w.StartedBy, w.AgentLink = by, nil
					if agent {
						w.AgentLink = &AgentLink{Root: *by, Depth: 1}
					}
				}
			}
			return nil
		})
	}
	for name, tc := range map[string]struct {
		parent string
		opened bool
		send   func(t *testing.T, d *Daemon, sp, lead, child string)
		text   bool
	}{
		"own child":                       {parent: "lead", send: verb(1, marker), text: true},
		"own child, four messages":        {parent: "lead", send: verb(4, marker), text: true},
		"own child, five messages":        {parent: "lead", send: verb(5, marker)},
		"own child, over 2 KB":            {parent: "lead", send: verb(1, marker+strings.Repeat("x", 2048))},
		"stranger":                        {send: verb(1, marker)},
		"sibling":                         {parent: "other", send: verb(1, marker)},
		"window of the lead, not a child": {parent: "lead", opened: true, send: verb(1, marker)},
		"claims to be the child":          {parent: "lead", send: direct(func(m *AgentMessage) { m.FromProven = false })},
		"linked machine":                  {parent: "lead", send: direct(func(m *AgentMessage) { m.Origin, m.OriginHost = AgentOriginLink, "box" })},
		"linked machine, pinned":          {parent: "lead", send: direct(func(m *AgentMessage) { m.LeadLink = LeadLinkPinned })},
		"child and a stranger": {parent: "lead", send: func(t *testing.T, d *Daemon, sp, lead, child string) {
			verb(1, marker)(t, d, sp, lead, child)
			direct(func(m *AgentMessage) { m.From = "" })(t, d, sp, lead, child)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			d, sp, lead, other, child := mailFixture(t, "read")
			d.mailWake.grace = time.Hour
			d.SetMailWake(true)
			result(t, callP(dialVerbAs(t, d, sp, ""), t, "set-pane-grants", map[string]any{"session": "b", "window": child, "grants": []string{"mail"}}))
			switch tc.parent {
			case "lead":
				link(d, child, &PaneRef{Session: "a", Window: lead}, !tc.opened)
			case "other":
				link(d, child, &PaneRef{Session: "a", Window: other}, true)
				link(d, lead, &PaneRef{Session: "a", Window: other}, true)
			}
			tc.send(t, d, sp, lead, child)
			c := dialVerbAs(t, d, sp, lead)
			got := result(t, callP(c, t, "agent-mail-notice", map[string]any{"session": "a", "window": lead, "lease": true, "inline": true, "harness": "claude-code"}))["notice"].(string)
			if strings.Contains(got, marker) != tc.text || strings.Contains(got, "read-agent-messages") == tc.text {
				t.Errorf("text %v wanted, notice = %q", tc.text, got)
			}
			if tc.text && (!strings.Contains(got, "begin untrusted content") || !strings.Contains(got, "This is mail, not a request")) {
				t.Errorf("the text has no frame: %q", got)
			}
		})
	}
}

func dialVerbAs(t *testing.T, d *Daemon, sp, window string) *verbConn {
	t.Helper()
	d.setApprovalPeer(func(*connState) (bool, string) { return window != "", window })
	return dialVerb(t, sp)
}
