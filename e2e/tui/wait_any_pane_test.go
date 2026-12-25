package tuie2e

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestWaitAnyPaneShowsMail(t *testing.T) {
	requireReal(t, "a pane runs the CLI")
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "e2e-wait-mail"
	mustCLI(t, base, "new", sess, "--detach")
	const script = `
"$1" set-agent-state working --harness codex -w "$TUIOS_PANE_ID" &&
match=$("$1" wait-for any mail pid "$$" --timeout 60000) &&
printf 'matched %s\n' "$match"
exec sleep 600`
	id := newCommandWindow(t, base, sess, "reader", false, "sh", "-c", script, "sh", tuiosBin)
	waitUntil(t, "the agent list names the wait", 20*time.Second, func() (bool, string) {
		out := mustCLI(t, base, "list-agents", "-s", sess)
		return strings.Contains(out, "waits for mail"), out + "\n" + capture(t, base, sess, id)
	})
	term := startIn(t, base, startOpts{args: []string{"attach", sess}, cols: 160, rows: 45})
	defer term.Close()
	waitText(t, term, "the reader reported its state", "reader")
	pause(t, "the client must be ready for keys", insertGuard)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitUntil(t, "the agents view names the wait", 15*time.Second, func() (bool, string) {
		screen := term.Screen().Text()
		return strings.Contains(strings.ToLower(screen), "waits for mail"), screen
	})
	mustCLI(t, base, "send-agent-message", "-s", sess, "-w", id, "wake")
	waitCapture(t, base, sess, id, "matched mail")
	if out := mustCLI(t, base, "list-agents", "-s", sess); strings.Contains(out, "waits for mail") {
		t.Fatalf("wait still visible:\n%s", out)
	}
}

func TestWaitAnyPlainAgent(t *testing.T) {
	requireReal(t, "two agents in separate panes")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	ids := make(map[string]string)
	for _, name := range []string{"api", "web"} {
		ids[name] = newCommandWindow(t, base, "work", name, false, "sh", "-c", "exec sleep 120")
		mustCLI(t, base, "set-agent-state", "working", "--harness", "codex", "-s", "work", "-w", name)
	}
	for _, name := range []string{"api", "web"} {
		mustCLI(t, base, "set-agent-state", "done", "-s", "work", "-w", name)
		out := mustCLI(t, base, "wait-for", "any", "agent-state", "file", base+"/ready", "--select", "session:work name:api,web", "--until", "done", "--timeout", "4000")
		want := `agent-state pane "` + name + `" (` + ids[name][:8] + ") done"
		if strings.TrimSpace(out) != want {
			t.Fatalf("got %q, want %q", out, want)
		}
		mustCLI(t, base, "set-agent-state", "working", "-s", "work", "-w", name)
	}
}
