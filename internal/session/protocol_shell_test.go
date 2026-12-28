package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestShellProtocolFollowsForegroundReporter(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s, _, w := twoWindowSession(t, d, "proof")
	dir := t.TempDir()
	body := "stty raw -echo\nprintf '\\033[?2004h\\033[2J\\033[H> \\033[2mtype a prompt\\033[0m'\ncat >/dev/null; :\n"
	if err := os.WriteFile(filepath.Join(dir, "agent-proto"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	d.toolBin = func() (string, error) { return "/bin/bash", nil }
	runInPane(t, d, s, w, "cd "+dir+" && /bin/bash agent-proto --protocol codex -- worker")
	pty := s.GetPTY(ptyIDOfWindow(t, s, w))
	var info foregroundInfo
	eventually(t, "the manual adapter is in front and accepts paste", 3*time.Second, func() bool {
		var ok bool
		info, ok = d.foregroundResolver(s)(pty.ID)
		return ok && !info.atShell() && len(info.argv) > 1 && info.argv[1] == "agent-proto" && pty.BracketedPasteOn()
	})
	cs := &connState{peerPID: info.pid, done: make(chan struct{})}
	if _, err := d.verbSetAgentState(cs, mustJSON(map[string]any{"session": "proof", "window": w, "state": "idle", "harness": "codex"})); err != nil {
		t.Fatal(err)
	}
	if got := d.paneProtocol(w); got != "codex" {
		t.Errorf("manual protocol = %q", got)
	}
	if d.understandsQueue(s, &WindowState{PTYID: pty.ID}, info.pid) {
		t.Fatal("treated an unflagged adapter as a queue ticket reader")
	}
	if why, _ := d.mailProof(s, w); why != "" {
		t.Errorf("mail held: %s", why)
	}
	paintPane(t, pty, "> unsent")
	if why, _ := d.mailProof(s, w); why != mailHeldDraft {
		t.Errorf("draft held: %q", why)
	}
	close(cs.done)
	eventually(t, "the shell loses the protocol mark", time.Second, func() bool { return d.paneProtocol(w) == "" })
}
