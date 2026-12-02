package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func openMailThread(t *testing.T, out *lockedBuffer, cols, rows int, body string) *tuitest.Terminal {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	if o, err := tuiosCLI(t, base, "new", "e2e-ctrlp", "--detach"); err != nil {
		t.Fatalf("create detached session: %v: %s", err, o)
	}
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-ctrlp"}, out: out, cols: cols, rows: rows})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Alt(tuitest.Esc)); err != nil {
		t.Fatalf("normalise to window mode: %v", err)
	}
	waitWindowMode(t, term)
	renameWindow(t, term, "REVIEWER")
	if o, err := tuiosCLI(t, base, "send-agent-message", "-s", "e2e-ctrlp", "-w", "human",
		"--from", "REVIEWER", "--subject", "build steps", body); err != nil {
		t.Fatalf("send-agent-message failed: %v\n%s", err, o)
	}
	if err := term.WaitForText("REVIEWER to you: build steps", uiTimeout); err != nil {
		t.Fatalf("the dock never announced the mail: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Ctrl('b'), "M"); err != nil {
		t.Fatalf("open the Inbox on mail: %v", err)
	}
	if err := term.WaitForText("Mail  1", uiTimeout); err != nil {
		t.Fatalf("the Inbox never listed the mail: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys("m"); err != nil {
		t.Fatalf("open the mailbox: %v", err)
	}
	if err := term.WaitForText("REVIEWER → you  build steps", uiTimeout); err != nil {
		t.Fatalf("the mailbox never listed the thread: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("open the thread: %v", err)
	}
	if err := term.WaitForText("--- end untrusted content ---", uiTimeout); err != nil {
		t.Fatalf("the thread view never showed the message: %v\n%s", err, term.Snapshot())
	}
	_ = term.WaitStable(uiTimeout)
	return term
}

const mailCopyBody = "Run these:\n  make build\n\tgo test ./...\n    deep indent stays"

// TestMailThreadCopiesTheMessage presses y in the mailbox thread view. The
// clipboard gets the message as it was sent, with its indent and its tab, and
// no gutter. The view draws the indent too. The artifact is the frame
// mail-thread-copy.
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md): with the mail_copy case cut
// from handleAgentMailInput, the test fails at "y copied nothing".
func TestMailThreadCopiesTheMessage(t *testing.T) {
	out := &lockedBuffer{}
	term := openMailThread(t, out, 0, 0, mailCopyBody)
	gutter := "│ "
	for _, want := range []string{gutter + "  make build", gutter + "    go test ./...", gutter + "    deep indent stays"} {
		if !strings.Contains(term.Snapshot(), want) {
			t.Fatalf("ASSERTION: the thread view does not keep the indent of %q:\n%s", want, term.Snapshot())
		}
	}
	from := len(clipboardWrites(out))
	if err := term.SendKeys("y"); err != nil {
		t.Fatal(err)
	}
	got := rawWrite(t, term, out, from, "ASSERTION: y copied nothing")
	if got != mailCopyBody {
		t.Fatalf("ASSERTION: y copied\n%q\nwant the message as it was sent\n%q", got, mailCopyBody)
	}
	if err := term.WaitForText("Copied the message from REVIEWER.", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the copy said nothing: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "mail-thread-copy")
	alive(t, term, "after copying a message")
}
