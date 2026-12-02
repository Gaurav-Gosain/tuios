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

const mailSelectLong = "beta keeps going with plain words so that the line runs well past the edge of the panel and wraps onto more rows than one, then a few more words to be sure it wraps twice"

const mailSelectBody = "alpha one\n" + mailSelectLong + "\ngamma three"

// TestMailThreadDragSelects drags over three lines of a message in the
// mailbox thread view, from inside the first line to inside the last, across
// a line that wraps. The clipboard gets the text as it was sent: no gutter,
// and the wrapped line as one line. The artifact is the frame
// mail-thread-select, with the selection drawn.
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md): with the agentMailPress call
// cut from OverlayMouseClick, the press drags the panel and the test fails at
// "the drag copied nothing".
func TestMailThreadDragSelects(t *testing.T) {
	out := &lockedBuffer{}
	term := openMailThread(t, out, 0, 0, mailSelectBody)
	c0, r0 := mustFind(t, term, "alpha one")
	c1, r1 := mustFind(t, term, "gamma three")
	if r1-r0 < 3 {
		t.Fatalf("the long line did not wrap: rows %d to %d\n%s", r0, r1, term.Snapshot())
	}
	from := len(clipboardWrites(out))
	mousePress(t, term, c0+len("alpha "), r0, tuitest.MouseLeft, 0)
	for row := r0; row <= r1; row++ {
		mouseMotion(t, term, c1+len("gamm"), row, tuitest.MouseLeft, 0)
	}
	_ = term.WaitStable(uiTimeout)
	saveFrame(t, term, "mail-thread-select")
	mouseRelease(t, term, c1+len("gamm"), r1, tuitest.MouseLeft, 0)
	got := rawWrite(t, term, out, from, "ASSERTION: the drag copied nothing")
	want := "one\n" + mailSelectLong + "\ngamma"
	if got != want {
		t.Fatalf("ASSERTION: the drag copied\n%q\nwant\n%q", got, want)
	}
	if err := term.WaitForText("Copied 3 lines.", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the drag said nothing: %v\n%s", err, term.Snapshot())
	}
	if c, r := mustFind(t, term, "alpha one"); c != c0 || r != r0 {
		t.Fatalf("ASSERTION: the drag moved the panel from %d,%d to %d,%d", c0, r0, c, r)
	}
	alive(t, term, "after a drag selection in a mail thread")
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
