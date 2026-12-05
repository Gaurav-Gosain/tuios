package tuie2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

// The apps' shared model, end to end over the phone's SSH link: an agent's
// hook holds a risky approval, the model's Inbox lifts it into the decision
// card, the model answers it as the person, the hook gets allow, and the
// close event takes it out of the Inbox.
//
// The artifact is app-model.txt under artifactDir: the Inbox at each step
// and the hook's answer.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - with ReplyApproval (internal/daemonclient/agents.go) sending no
//     risk_ack, the daemon refuses the allow and the test fails at "answer
//     the approval".
//   - with Answerable (internal/appui/inbox.go) returning false, the Inbox
//     has no decision card and the test fails at "the decision card holds
//     the approval".
func TestAppModelAnswersAnApprovalOverSSH(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	cfg := "[hosts.phone]\nallow = [\"list\", \"mail\", \"open\", \"write\", \"respond\"]\n\n[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 120\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if out, err := tuiosCLI(t, base, "new", "appmodel", "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}

	var log strings.Builder
	step := func(format string, args ...any) {
		fmt.Fprintf(&log, format+"\n", args...)
	}
	defer func() {
		path := filepath.Join(artifactDir(t), "app-model.txt")
		if err := os.WriteFile(path, []byte(log.String()), 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
		t.Logf("artifact: %s", path)
	}()

	signer, _, err := dial.LoadKey(t.TempDir(), "e2e-phone")
	if err != nil {
		t.Fatalf("make the device key: %v", err)
	}
	srv := startAppSSHServer(t, base, signer.PublicKey())
	link, err := dial.NewSSHLink(dial.SSHConfig{
		Addr: srv.addr, User: "phone", Device: "phone", Key: signer,
		KnownHostFile: filepath.Join(t.TempDir(), "known_host"), ClientVersion: "e2e",
	})
	if err != nil {
		t.Fatalf("start the link: %v", err)
	}
	remote := daemonclient.NewRemote(link, "e2e")
	defer remote.Close()
	model := appui.NewModel(remote, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go model.Watch(ctx)
	waitUntil(t, "the model is live", uiTimeout, func() (bool, string) {
		st := model.State()
		return st.Up && len(st.Sessions) > 0, fmt.Sprintf("up=%v sessions=%d err=%s", st.Up, len(st.Sessions), st.Err)
	})
	step("model live, sessions: %d", len(model.State().Sessions))

	hook := filepath.Join(workDirIn(t, base), "hook.json")
	agent := newPaneRunning(t, base, "appmodel", "cleaner", writeAgentScript(t, base, "approve.sh", approvalAgent(hook)))
	var st appui.State
	waitUntil(t, "the decision card holds the approval", shellTimeout, func() (bool, string) {
		st = model.State()
		d := st.Inbox.Decision
		return d != nil && d.Item.Window == agent, fmt.Sprintf("%+v items=%d", st.Inbox, len(st.Items))
	})
	it := *st.Inbox.Decision.Item
	step("decision card: %s %q risk=%v options=%v, waiting=%d working=%d failed=%d", it.Kind, it.Summary, it.Risk, it.Options, len(st.Inbox.Waiting), len(st.Inbox.Working), len(st.Inbox.Failed))
	if len(it.Risk) == 0 {
		t.Fatalf("the approval came without its risk: %+v", it)
	}

	if err := model.Approve(it, false); err != nil {
		t.Fatalf("answer the approval: %v", err)
	}
	got := waitFile(t, hook, func(s string) bool { return s != "" }, "the hook's answer")
	step("hook answer: %s", strings.TrimSpace(got))
	if !strings.Contains(got, `"allow"`) {
		t.Fatalf("the hook did not get allow: %s", got)
	}
	waitUntil(t, "the approval leaves the Inbox", shellTimeout, func() (bool, string) {
		st = model.State()
		for _, x := range st.Items {
			if x.RequestID == it.RequestID || x.Window == agent && x.Kind == daemonclient.AttentionApproval {
				return false, fmt.Sprintf("%+v", x)
			}
		}
		return st.Inbox.Decision == nil, fmt.Sprintf("%+v", st.Inbox)
	})
	step("Inbox after the answer: decision=%v count=%d", st.Inbox.Decision != nil, st.Inbox.Count())
}
