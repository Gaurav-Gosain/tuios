package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
)

func runTurnAgent(t *testing.T, cli func(...string) (string, error), session, window string) {
	t.Helper()
	dir := t.TempDir()
	bin, script := filepath.Join(dir, "claude"), filepath.Join(dir, "turn.sh")
	testutil.CopyBash(t, bin)
	body := "printf '\\033[?2004h'\n" + strings.Replace(draftBoxScript, `case "$c" in`, `case "$c" in
 $'\x1b') IFS= read -r -n5 bracket; continue ;;`, 1)
	if err := os.WriteFile(script, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := cli("send-text", "-s", session, "-w", window, bin+" "+script+"\n"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	waitUntil(t, "the working agent draws its box", uiTimeout, func() (bool, string) {
		out, _ := cli("capture-pane", "-s", session, "-w", window)
		return strings.Contains(out, "fakebox ready"), out
	})
}

func TestCockpitWaitingMessages(t *testing.T) {
	base, _ := turnThreadBase(t, "")
	term := startEchoClient(t, base)
	sendReply(t, term, "Check the header.")
	sendReply(t, term, "Check the footer.")
	waitText(t, term, "the queue", "Check the header.", "Check the footer.", "Q select")
	sendKeys(t, term, "Q")
	waitText(t, term, "selected message", "s Send now", "e Edit", "x Remove")
	sendKeys(t, term, "e")
	waitText(t, term, "edit", "Edit queued message")
	sendKeys(t, term, tuitest.End, " Use blue.", tuitest.Enter)
	waitText(t, term, "updated message", "Check the header. Use blue.", "Write a reply.")
	check := func(want ...string) {
		t.Helper()
		out, err := tuiosCLI(t, base, "queue", "ls", "-s", "api")
		if err != nil || strings.Count(out, "waiting") != len(want) {
			t.Fatalf("queue: %s %v", out, err)
		}
		for _, text := range want {
			_, rest, ok := strings.Cut(out, text)
			if !ok {
				t.Fatalf("missing %q in %s", text, out)
			}
			out = rest
		}
	}
	check("Check the header. Use blue.", "Check the footer.")
	row, col := findText(t, term, "Send now")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	waitText(t, term, "sent", "Sent, waiting for")
	check("Check the footer.")
	pane, _ := tuiosCLI(t, base, "capture-pane", "-s", "api", "-w", "header-fix")
	if !strings.Contains(pane, "sent: Check the header. Use blue.") || strings.Contains(pane, "Check the footer.") {
		t.Fatal(pane)
	}
	sendKeys(t, term, "Q")
	waitText(t, term, "remove", "x Remove")
	sendKeys(t, term, "x")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "Check the footer.") }, uiTimeout); err != nil {
		t.Fatal(term.Snapshot())
	}
	check()
}
