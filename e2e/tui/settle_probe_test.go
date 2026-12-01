package tuie2e

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestSettleProbeCountsEveryByte is the check on settled. A client attached to
// a daemon writes to its terminal before its writer exists: the line that
// starts the daemon, the nest probe and the capability probe. Each must be in
// the count a settle probe answers with, or settled could return with the end
// of a frame still unread. So must a host sequence, which goes out apart from
// the frames: the pointer shape a press on a title bar sets. On an idle client
// the terminal has read exactly the bytes the client counted, no more.
func TestSettleProbeCountsEveryByte(t *testing.T) {
	requireReal(t, "counts the bytes a client process writes to its terminal")
	base := t.TempDir()
	out := &lockedBuffer{}
	term := startIn(t, base, startOpts{args: []string{"new", "settle-count"}, out: out})
	waitBoot(t, term)
	marks := settleMarksOf(term)
	if marks == "" {
		t.Fatal("the client was started without the settle_marks knob")
	}
	agree := func(when string) {
		t.Helper()
		waitUntil(t, "the terminal has read exactly the bytes the client counted, "+when, bootTimeout, func() (bool, string) {
			a := settleProbe(t, term, marks)
			if !a.screen && os.Getenv("TUIOS_CELL_FRAME") != "0" {
				t.Fatal("ASSERTION: a client with its own screen answered screen=false")
			}
			n, _ := term.Progress()
			return n == a.sent, fmt.Sprintf("the terminal read %d bytes and the client counted %d (screen=%v)", n, a.sent, a.screen)
		})
	}
	agree("after the boot")

	newWindow(t, term)
	box := settledScreenBoxes(t, term, 1)[0]
	mouseClick(t, term, box.X+box.Width/2, box.Y, tuitest.MouseLeft, 0)
	waitUntil(t, "the client set the pointer shape on the host", uiTimeout, func() (bool, string) {
		return strings.Contains(out.String(), "\x1b]22;grabbing"), "no OSC 22 grabbing in the client's output"
	})
	agree("after a pointer shape")
}
