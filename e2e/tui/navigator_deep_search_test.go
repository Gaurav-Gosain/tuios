package tuie2e

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestNavigatorFindsTextInTheScrollback is #2472: the navigator search finds
// a pane by a line it printed long ago, past the lines the navigator reads
// for its preview. The logs pane in work prints the marker and then 120
// lines, so the marker is only in its scrollback. The search from home lists
// logs with the marker line, and Enter goes there.
//
// How it could pass wrongly, written down first:
//   - The marker could still be in the lines the navigator reads itself. The
//     test checks the last 40 lines of logs hold no marker before it searches.
//   - The row could come from the pane's name. The query is the marker, which
//     no name or title holds.
//
// Negative control: with the deep search not scheduled, the search answers
// "No pane matches" and the test fails at "the search found logs".
func TestNavigatorFindsTextInTheScrollback(t *testing.T) {
	base, logs := navigatorSessions(t)
	if o, err := tuiosCLI(t, base, "new-window", navDecoy, "-s", "work", "--no-focus"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, o)
	}
	if o, err := tuiosCLI(t, base, "send-text", "-s", "work", "-w", "logs", "seq 1 120"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, o)
	}
	if o, err := tuiosCLI(t, base, "send-keys", "-s", "work", "-w", "logs", "Enter"); err != nil {
		t.Fatalf("send-keys: %v\n%s", err, o)
	}
	deadline := time.Now().Add(uiTimeout)
	for {
		out, _ := tuiosCLI(t, base, "capture-pane", "-s", "work", "-w", "logs")
		if printedLine(out, "120") {
			if strings.Contains(out, navMarker) {
				t.Fatalf("the marker is still on the screen of logs, so the search proves nothing:\n%s", out)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("logs never printed 120:\n%s", out)
		}
		time.Sleep(150 * time.Millisecond)
	}

	term := navClient(t, base, nil)
	openNavigator(t, term, "work")
	sendKeys(t, term, "/")
	if err := term.SendKeys(navMarker); err != nil {
		t.Fatalf("type the query: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		for l := range strings.SplitSeq(s.Text(), "\n") {
			if row := navListRow(l); strings.Contains(row, "logs") && strings.Contains(row, navMarker) {
				return true
			}
		}
		return false
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the search found logs with the marker line: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, artifactDir(t), "deep-search")
	sendKeys(t, term, tuitest.Enter)
	deadline = time.Now().Add(uiTimeout)
	for focusedIn(t, base, "work") != logs {
		if time.Now().After(deadline) {
			t.Fatalf("enter did not focus logs\n%s", term.Snapshot())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func printedLine(screen, line string) bool {
	for l := range strings.SplitSeq(screen, "\n") {
		if strings.TrimSpace(l) == line {
			return true
		}
	}
	return false
}
