package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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

// TestAVerbThatRanLongChecksTheLinkPolicyAgain: a link loses open while its
// command, its window or its surface runs. It gets no output of them.
func TestAVerbThatRanLongChecksTheLinkPolicyAgain(t *testing.T) {
	d, sp, _, _, _ := scopeFixture(t)
	policy := func(allow ...string) {
		d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: allow}})
	}
	closeSurface := func() {
		c := dialVerb(t, sp)
		list := result(t, callP(c, t, "tml-list", nil))
		surfaces, _ := list["surfaces"].([]any)
		if len(surfaces) != 1 {
			t.Errorf("setup: the surfaces are %v", list)
			return
		}
		id := surfaces[0].(map[string]any)["surface"]
		result(t, callP(c, t, "tml-close", map[string]any{"surface": id, "value": afterCut}))
	}
	for _, tc := range []struct {
		verb   string
		params map[string]any
		finish func()
	}{
		{"exec", map[string]any{"line": "sleep 2; echo " + afterCut, "cwd": t.TempDir()}, func() {}},
		{"new-window", map[string]any{"session": "a", "command": []string{"sh", "-c", "sleep 2; exit 3"}, "wait": true, "focus": false}, func() {}},
		{"tml-open", map[string]any{"session": "a", "doc": "<col><text>x</text></col>", "target": "pane", "wait": true}, closeSurface},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			policy(config.LinkAllowOpen, config.LinkAllowList, config.LinkAllowMail, config.LinkAllowWrite, config.LinkAllowRespond)
			c := dialLink(t, sp)
			result(t, linkPeer(t, c, "laptop"))
			wantNothingShown(t, tc.verb, waitThrough(t, c, tc.verb, tc.params, func() {
				policy(config.LinkAllowList)
				tc.finish()
			}))
		})
	}
}

// TestAWaitKeepsItsResultWhenTheSessionIsRenamed: a new name takes no access
// away.
func TestAWaitKeepsItsResultWhenTheSessionIsRenamed(t *testing.T) {
	d, sp, a1, a2, _ := scopeFixture(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	d.manager.grants.set(a1, new(GrantRead))
	sess := d.manager.GetSession("a")
	w, _ := findWindowState(sess.GetState(), a2)
	resp := waitThrough(t, dialVerb(t, sp), "wait-for", map[string]any{"condition": "window-output", "session": "a", "window": a2, "pattern": "after_rename", "timeout": 15000}, func() {
		if _, err := d.manager.RenameSession("a", "renamed"); err != nil {
			t.Error(err)
		}
		_, _ = sess.GetPTY(w.PTYID).Write([]byte("echo after_rename\r"))
	})
	if res := result(t, resp); res["matched"] != true {
		t.Errorf("wait-for answered %v", res)
	}
}

// TestAWaitChecksTheReachAgain: the watched pane moves to a session that the
// caller does not reach. The caller named it by ID, by name or not at all.
func TestAWaitChecksTheReachAgain(t *testing.T) {
	for _, tc := range []struct {
		name string
		own  bool
		held Grants
		by   func(id, name string) string
	}{
		{"pane with read", false, GrantRead, func(id, _ string) string { return id }},
		{"connection held to its own session", true, GrantAdmin, func(id, _ string) string { return id }},
		{"named by its name", true, GrantAdmin, func(_, name string) string { return name }},
		{"not named", true, GrantAdmin, func(_, _ string) string { return "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, sp, a1, a2, _ := scopeFixture(t)
			d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
			d.manager.grants.set(a1, &tc.held)
			c := dialVerb(t, sp)
			if tc.own {
				restrict(t, c, map[string]any{"scope": "own"})
			}
			sess := d.manager.GetSession("a")
			if err := sess.RenameDaemonWindow(a2, "watched"); err != nil {
				t.Fatal(err)
			}
			if err := sess.FocusDaemonWindow(a2); err != nil {
				t.Fatal(err)
			}
			w, _ := findWindowState(sess.GetState(), a2)
			pty := sess.GetPTY(w.PTYID)
			params := map[string]any{"condition": "window-output", "session": "a", "window": tc.by(a2, "watched"), "pattern": afterCut, "timeout": 6000}
			wantNothingShown(t, "wait-for", waitThrough(t, c, "wait-for", params, func() {
				d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
				result(t, callP(dialVerb(t, sp), t, "move-window", map[string]any{"session": "a", "window": a2, "to_session": "b"}))
				d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
				_, _ = pty.Write([]byte("echo " + afterCut + "\r"))
			}))
		})
	}
}

// TestAShortVerbChecksOnce: a verb that ran for less than a second, with no
// change of the rights, does not check them again.
func TestAShortVerbChecksOnce(t *testing.T) {
	d, _, a1, _, _ := scopeFixture(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	d.manager.grants.set(a1, new(Grants))
	cs := &connState{}
	a := d.admission("capture-pane")
	if verr := d.accessTaken(cs, a); verr != nil {
		t.Errorf("nothing changed, and the verb was checked again: %v", verr)
	}
	late := a
	late.at = late.at.Add(-2 * accessRecheckAfter)
	if d.accessTaken(cs, late) == nil {
		t.Error("a verb that ran for two seconds was not checked again")
	}
	d.manager.grants.set(a1, new(Grants))
	if d.accessTaken(cs, a) == nil {
		t.Error("the rights changed, and the verb was not checked again")
	}
}

// TestAWaitChecksACallerThatHeldEveryRight: the caller may do everything at the
// start. The person moves the watched pane and leaves the caller only read.
func TestAWaitChecksACallerThatHeldEveryRight(t *testing.T) {
	for _, byDefault := range []bool{false, true} {
		t.Run(map[bool]string{false: "admin", true: "default rights"}[byDefault], func(t *testing.T) {
			d, sp, a1, a2, _ := scopeFixture(t)
			d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
			if !byDefault {
				d.manager.grants.set(a1, new(GrantAdmin))
			}
			sess := d.manager.GetSession("a")
			w, _ := findWindowState(sess.GetState(), a2)
			pty := sess.GetPTY(w.PTYID)
			params := map[string]any{"condition": "window-output", "session": "a", "window": a2, "pattern": afterCut, "timeout": 6000}
			wantNothingShown(t, "wait-for", waitThrough(t, dialVerb(t, sp), "wait-for", params, func() {
				d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
				result(t, callP(dialVerb(t, sp), t, "move-window", map[string]any{"session": "a", "window": a2, "to_session": "b"}))
				d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
				d.manager.grants.set(a1, new(GrantRead))
				_, _ = pty.Write([]byte("echo " + afterCut + "\r"))
			}))
		})
	}
}

// TestAnAnswerThatWasGivenIsReported: a lead answers a prompt that the person
// handed to it. The answer uses the handover up, and other rights change at the
// same time. The lead still reads that the child has the answer.
func TestAnAnswerThatWasGivenIsReported(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	id := f.promptID()
	result(t, f.hand(id))
	f.d.manager.grants.set(f.lead, new(GrantRead|GrantWrite))
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				f.d.manager.grants.set("some-other-pane", new(GrantRead))
			}
		}
	}()
	resp := f.answer(f.lead, "approve", id)
	close(stop)
	<-done
	if resp["error"] != nil {
		t.Errorf("the child has the answer, and respond says: %v", resp["error"])
	}
}

func refusedAtTheEnd(t *testing.T, d *Daemon, verb, root string, params map[string]any) {
	t.Helper()
	policy := func(allow ...string) {
		d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: allow, FilesRoots: []string{root}}})
	}
	policy(config.LinkAllowOpen, config.LinkAllowFiles)
	cs := &connState{viaLink: true, linkPeer: "laptop", linkPeerSet: true, done: make(chan struct{})}
	a := d.admission(verb)
	entry := verbRegistry()[verb]
	handler := entry.handler
	entry.handler = func(d *Daemon, cs *connState, params json.RawMessage) (any, *verbError) {
		out, verr := handler(d, cs, params)
		if verr != nil {
			t.Fatalf("setup: %s: %v", verb, verr)
		}
		policy(config.LinkAllowList)
		return out, verr
	}
	if _, verr := d.answerVerb(cs, a, entry, mustJSON(params)); verr == nil || verr.Code != ErrVerbForbidden {
		t.Fatalf("setup: %s was not refused: %v", verb, verr)
	}
}

// TestARefusedOpenPaneLeavesNoProgram: the caller gets no ID, so nobody could
// end the program.
func TestARefusedOpenPaneLeavesNoProgram(t *testing.T) {
	d, _, _, _, _ := scopeFixture(t)
	refusedAtTheEnd(t, d, "open-pane", t.TempDir(), map[string]any{"command": []string{"sleep", "600"}, "width": 80, "height": 24})
	left := func() int {
		d.hostedPanesMu.Lock()
		defer d.hostedPanesMu.Unlock()
		return len(d.hostedPanes)
	}
	for until := time.Now().Add(5 * time.Second); left() != 0 && time.Now().Before(until); {
		time.Sleep(20 * time.Millisecond)
	}
	if n := left(); n != 0 {
		t.Errorf("%d programs run with no connection", n)
	}
}

// TestARefusedFileStreamClosesItsFile: the same for a file that is read or
// written.
func TestARefusedFileStreamClosesItsFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the open files are read from /proc")
	}
	d, _, _, _, _ := scopeFixture(t)
	dir := realPath(t.TempDir())
	path := filepath.Join(dir, "f")
	if err := os.WriteFile(path, []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"read", "write"} {
		params := map[string]any{"path": path, "mode": mode}
		if mode == "write" {
			params["length"], params["part_id"] = 4, "a1"
		}
		refusedAtTheEnd(t, d, "open-file-stream", dir, params)
		fds, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		for _, fd := range fds {
			if to, _ := os.Readlink("/proc/self/fd/" + fd.Name()); strings.HasPrefix(to, dir) {
				t.Errorf("%s: %s is still open", mode, to)
			}
		}
	}
}

const verbsCheckedAgain = `
	access-question add-reply-history add-task agent-activity agent-hook-event agent-mail-notice agent-message-receipts
	agent-preset agent-readiness agent-statusline-event agent-transcript answer-ask answer-prompt arrange
	artifact-list ask-agent ask-human askpass attach-presence attach-task block-task bundle-worktree
	cancel-queued capture-pane check-hold checkpoint-diff claim-task clear-history close-pane command-history
	compare-fan connect-host daemon-upgrade-check delegate delete-buffer detach-client detach-task
	disconnect-host dismiss-attention display-env drop-files env-approve env-list env-revoke env-show exec
	explain-agent-detect explain-agent-screen fan file-abort file-check file-commit file-drop-dir file-hash
	file-find file-list file-mkdir file-preview-run file-preview file-read file-remove file-rename file-stat file-trash
	file-untrash file-walk finish-task focus-window forget-conversation get-agent-state get-approval
	get-keep-awake get-note get-option get-task-attachment get-task-dispatch get-task get-window hello
	host-speed-test judge-fan keep-fan layout-template layout-tree list-access list-agents list-attention
	list-buffers list-checkpoints list-clients list-conversations list-dock-components list-glyphs list-holds
	list-hooks list-host-agents list-host-sessions list-hosts list-keys list-options list-pipe-panes list-ports
	list-programs list-push list-queued list-recordings list-rex list-routes list-sessions list-slow-commands
	list-tasks list-themes list-verbs list-windows list-workspaces list-worktrees mark-attention mark-recording
	mute-host new-session new-window new-worktree open-file-stream open-host-connection open-pane
	open-tree-stream pane-agent pane-calls pane-cwd pane-grants pane-history pane-kitty-medium pane-ports
	pane-usage paste-buffer paste-image paste-pane-image peek-prompt pipe-pane pip place-agent plugin-cell
	plugin-confirm plugin-notify popup port-connect prompt queue-prompt rail-pane read-agent-messages read-agent
	read-dir record-pane refresh-dock register-push release-agent-message release-hold release-task remove-push
	remove-task reply-approval reply-history report-agent-activity report-program-status report-viewer
	request-access request-approval resize-pane resize-window resize resolve-pane restore-checkpoint
	resume-agent retry-host review-diff review-note review-revert review-stage rex-close rex-pane rex-show
	run-command run-task-verify run screenshot search-panes select-workspace send-keys send-review send-text
	session-info set-agent-meta set-agent-quiet set-agent-session set-agent-state set-buffer set-keep-awake
	set-layout-state set-layout-tree set-layout set-note set-option set-session-accent set-session-name
	set-session-order set-session-space set-task-dispatch set-task-stage set-window set-workspace-accent
	set-workspace-name set-workspace-order ship-commit ship-merge ship-pr ship-push ship-status show-buffer
	speed-test split-window ssh-agent-path start-agent stash-get stash-list stash-put stop-pipe-pane
	stop-recording stream-pane subscribe swap-window switch-session take-hold time-marks tml-close tml-get
	tml-input tml-list tml-open tml-patch tml-place tml-replace tml-validate transfer-answer transfer-cancel
	transfer-clear transfer-list transfer-pause transfer-resume transfer-start trp-pin trp-token-create
	trp-token-list trp-token-revoke trusted-repos unlock-worktree unsubscribe verify-fan wait-dir wait-for
	zoom-window
`

// TestEveryVerbHasARuleForAChangeOfAccess: a verb checks the access again when
// it ends, or keepsResult says why it does not. A new verb must choose. Put it
// in keepsResult only when it returns nothing that the caller could not know.
func TestEveryVerbHasARuleForAChangeOfAccess(t *testing.T) {
	checked := strings.Fields(verbsCheckedAgain)
	for verb := range verbRegistry() {
		_, keeps := keepsResult[verb]
		if again := slices.Contains(checked, verb); again == keeps {
			t.Errorf("%s: checked again %v, keeps its result %v. Put it in exactly one of verbsCheckedAgain and keepsResult", verb, again, keeps)
		}
	}
	for verb, why := range keepsResult {
		if _, ok := verbRegistry()[verb]; !ok || why == "" {
			t.Errorf("keepsResult[%q] = %q names no verb, or gives no reason", verb, why)
		}
	}
	for _, verb := range checked {
		if _, ok := verbRegistry()[verb]; !ok {
			t.Errorf("verbsCheckedAgain names %s, which is no verb", verb)
		}
	}
}
