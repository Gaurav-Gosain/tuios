package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

const afterCut = "written_after_the_cut"

func waitThrough(t *testing.T, c *verbConn, verb string, params map[string]any, during func()) map[string]any {
	t.Helper()
	done := make(chan map[string]any, 1)
	go func() { done <- callP(c, t, verb, params) }()
	select {
	case r := <-done:
		t.Fatalf("setup: %s did not wait: %v", verb, r)
	case <-time.After(700 * time.Millisecond):
	}
	during()
	return <-done
}

func wantNothingShown(t *testing.T, verb string, resp map[string]any) {
	t.Helper()
	mustRefuse(t, resp, ErrVerbForbidden, verb+" after the access was taken away")
	if strings.Contains(jsonParams(resp), afterCut) {
		t.Errorf("%s shows what was written after the cut: %v", verb, resp)
	}
}

func answeringAgent(t *testing.T, d *Daemon, sp string, sess *Session, window string) (id string, answer func()) {
	t.Helper()
	agentInPane(t, d, sess, window, "claude", "sleep 600\n")
	path := writeTranscript(t, filepath.Join(t.TempDir(), "p"), convA+".jsonl", ccRecord(t, "k", "Q", ""))
	if err := sess.JoinAgentTranscriptAs(window, "claude-code", "claude-code-jsonl", path, true); err != nil {
		t.Fatal(err)
	}
	result(t, callP(dialVerb(t, sp), t, "set-agent-state", map[string]any{"session": sess.Name(), "window": window, "state": "working", "harness": "claude-code"}))
	id = d.notePrompt(sess, window, "Q")
	d.queue.sent.typing(id, "Q", time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC))
	return id, func() {
		if err := os.WriteFile(path, []byte(ccRecord(t, "k", "Q", afterCut)), 0o600); err != nil {
			t.Error(err)
		}
	}
}

// TestAWaitChecksTheAccessOfAPaneAgain: the person takes the access of a pane
// away while the pane waits. The wait returns nothing of the other pane.
func TestAWaitChecksTheAccessOfAPaneAgain(t *testing.T) {
	d, sp, a1, a2, _ := scopeFixture(t)
	sess := d.manager.GetSession("a")
	w3, err := sess.AddDaemonWindow("Third", nil)
	if err != nil {
		t.Fatal(err)
	}
	id, answer := answeringAgent(t, d, sp, sess, a2)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	d.manager.grants.set(w3.ID, new(Grants))
	give := func(g Grants) { d.manager.grants.set(a1, &g) }
	typeAfter := func() { _, _ = sess.GetPTY(w3.PTYID).Write([]byte("echo " + afterCut + "\r")) }
	for _, tc := range []struct {
		verb   string
		params map[string]any
		held   Grants
		finish func()
	}{
		{"read-agent", map[string]any{"session": "a", "window": a2, "answer_to": id, "wait": "answer", "timeout": 20000}, GrantRead, answer},
		{"wait-for", map[string]any{"condition": "window-output", "window": w3.ID, "pattern": afterCut, "timeout": 20000}, GrantRead, typeAfter},
		{"ask-agent", map[string]any{"window": w3.ID, "text": "sleep 2; echo " + afterCut, "settle": 1500, "timeout": 15000}, GrantRead | GrantWrite, func() {}},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			give(tc.held)
			wantNothingShown(t, tc.verb, waitThrough(t, dialVerb(t, sp), tc.verb, tc.params, func() {
				give(0)
				tc.finish()
			}))
		})
	}
}

// TestAWaitChecksTheLinkPolicyAgain: the config takes list away from a linked
// machine while it waits for an answer.
func TestAWaitChecksTheLinkPolicyAgain(t *testing.T) {
	d, sp, _, a2, _ := scopeFixture(t)
	sess := d.manager.GetSession("a")
	id, answer := answeringAgent(t, d, sp, sess, a2)
	policy := func(allow ...string) {
		d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: allow}})
	}
	policy(config.LinkAllowList)
	c := dialLink(t, sp)
	result(t, linkPeer(t, c, "laptop"))
	wantNothingShown(t, "read-agent", waitThrough(t, c, "read-agent",
		map[string]any{"session": "a", "window": a2, "answer_to": id, "wait": "answer", "timeout": 20000}, func() {
			policy(config.LinkAllowOpen)
			answer()
		}))
}

// TestAWaitKeepsItsResultWhenOnlyTheTargetChanged: a pane that closed, or that
// shows a prompt now, takes no access away.
func TestAWaitKeepsItsResultWhenOnlyTheTargetChanged(t *testing.T) {
	d, sp, a1, a2, _ := scopeFixture(t)
	sess := d.manager.GetSession("a")
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	g := GrantRead | GrantWrite
	d.manager.grants.set(a1, &g)
	d.manager.grants.set(a2, new(Grants))
	resp := waitThrough(t, dialVerb(t, sp), "ask-agent", map[string]any{"window": a2, "text": "sleep 2; echo reply_text", "settle": 1500, "timeout": 15000}, func() {
		if err := sess.SetDaemonWindowAgentState(a2, AgentStateNeedsInput, "allow it?"); err != nil {
			t.Error(err)
		}
	})
	if res := result(t, resp); res["window"] != a2 {
		t.Errorf("ask-agent answered %v", res)
	}
	resp = waitThrough(t, dialVerb(t, sp), "wait-for", map[string]any{"condition": "window-exit", "window": a2, "timeout": 20000}, func() {
		if _, err := sess.CloseDaemonWindow(a2, ""); err != nil {
			t.Error(err)
		}
	})
	if res := result(t, resp); res["matched"] != true {
		t.Errorf("wait-for answered %v", res)
	}
}
