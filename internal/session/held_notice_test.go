package session

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestAnAgentInAHeldCheckoutIsToldOnce: two panes work in one checkout. One
// holds it. The hook of the other gets one line that names the holder. It gets
// the line again when the hook that got it did not commit it, after a
// compaction, and at no other time. The holder, and an
// agent beside the checkout or with only a file held in it, get nothing. The
// line has nothing of the reason, which another program wrote.
//
// Negative control: with heldNotice cut from verbAgentMailNotice, no line
// comes. With e.Window != window cut from tells, the holder gets one.
func TestAnAgentInAHeldCheckoutIsToldOnce(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "crew")
	holder := sess.GetState().Windows[0].ID
	if _, err := sess.AddDaemonWindow("Agent", nil); err != nil {
		t.Fatal(err)
	}
	agent := sess.GetState().Windows[1].ID
	repo, beside := makeCheckout(t), t.TempDir()
	from := func(window string) { d.setApprovalPeer(func(*connState) (bool, string) { return true, window }) }
	hold := func(id, thing, reason string) {
		t.Helper()
		from(holder)
		c := dialVerb(t, sp)
		mustHave(t, callVerb(t, c, "hold-thing", map[string]any{"id": id, "things": []string{thing}, "reason": reason}), "the holder got no hold")
	}
	ask := func(window, cwd string, more map[string]any) (string, any) {
		t.Helper()
		from(window)
		params := map[string]any{"session": "crew", "window": window, "cwd": cwd, "lease": true}
		for k, v := range more {
			params[k] = v
		}
		res := result(t, callVerb(t, dialVerb(t, sp), "agent-mail-notice", params))
		notice, _ := res["notice"].(string)
		return notice, res["lease"]
	}
	quiet := func(why, window, cwd string) {
		t.Helper()
		if got, _ := ask(window, cwd, nil); got != "" {
			t.Errorf("ASSERTION: %s was told: %q", why, got)
		}
	}
	src := filepath.Join(repo, "src")

	quiet("an agent with no hold near", agent, src)
	hold("request-01", "file:"+filepath.Join(repo, "a"), "one file")
	quiet("an agent whose checkout has one held file", agent, src)
	from(holder)
	result(t, callVerb(t, dialVerb(t, sp), "hold-thing", map[string]any{"id": "request-01", "release": true}))
	hold("request-02", "checkout:"+repo, "SECRET-REASON")

	quiet("the holder", holder, src)
	quiet("an agent in another folder", agent, beside)
	line, token := ask(agent, src, nil)
	if !strings.HasPrefix(line, "This checkout is held by pane ") || !strings.Contains(line, shortWindowID(holder)) || !strings.Contains(line, "tuios hold run checkout:. ") {
		t.Fatalf("ASSERTION: the agent was not told who holds the checkout: %q", line)
	}
	if strings.Contains(line, "SECRET") || strings.Contains(line, "\n") {
		t.Errorf("ASSERTION: the line shows text of another program: %q", line)
	}
	quiet("an agent whose hook has the line now", agent, src)
	waitFor(t, "the line comes again when its hook did not commit it", func() bool {
		line, token = ask(agent, src, nil)
		return line != ""
	})
	if ok := result(t, callVerb(t, dialVerb(t, sp), "agent-mail-notice", map[string]any{"session": "crew", "window": agent, "commit": token}))["committed"]; ok != true {
		t.Errorf("ASSERTION: the commit of the line answers %v", ok)
	}
	<-time.After(noticeLease + 100*time.Millisecond)
	quiet("an agent that was told", agent, src)
	if line, _ := ask(agent, src, map[string]any{"reset": true, "lease": false}); line == "" {
		t.Error("ASSERTION: a compacted agent was not told again")
	}
	quiet("an agent that was told after its compaction", agent, src)
	d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{config.LinkAllowMail, config.LinkAllowRespond}}})
	far := result(t, callVerb(t, linkAs(t, sp, "laptop", "pane-far"), "agent-mail-notice", map[string]any{"session": "crew", "window": agent, "cwd": src, "reset": true}))
	if far["notice"] != "" {
		t.Errorf("ASSERTION: a linked machine learned of a hold from a folder that it named: %v", far["notice"])
	}
}
