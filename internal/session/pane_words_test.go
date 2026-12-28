package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

// TestCdLineRunsOnlyTheCd: the shell in the pane can be any shell, and a
// folder can hold a quote of PowerShell or a ! of csh in its name.
func TestCdLineRunsOnlyTheCd(t *testing.T) {
	for dir, want := range map[string]string{
		"/srv/code":                     "cd '/srv/code'",
		"/srv/my code":                  "cd '/srv/my code'",
		"/srv/it's":                     "",
		"/srv/a’;touch PROBE;":          `cd "/srv/a’;touch PROBE;"`,
		"/srv/a!b":                      "",
		`/srv/a\'b`:                     "",
		"/srv/a\nb":                     "",
		"/srv/a" + string(rune(0x202e)): "",
		"srv":                           "",
		"":                              "",
	} {
		line, ok := CdLine(dir)
		if line != want || ok != (want != "") {
			t.Errorf("ASSERTION: CdLine(%q) = %q, %v, want %q", dir, line, ok, want)
		}
	}
	bin, err := exec.LookPath("fish")
	if err != nil {
		t.Skip("fish is not installed")
	}
	dir := filepath.Join(t.TempDir(), "a’b c")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line, _ := CdLine(dir)
	if out, err := exec.Command(bin, "-N", "-c", line+"; pwd").CombinedOutput(); err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "/a’b c") {
		t.Errorf("fish runs %s and is in %q (%v)", line, out, err)
	}
}

// TestRunSaysWhyAWordIsRefused: the person must learn what is wrong with it.
func TestRunSaysWhyAWordIsRefused(t *testing.T) {
	for word, want := range map[string]string{
		"a" + string(rune(0x202e)) + "b": "direction of text",
		"a\nb":                           "line break",
		`a\';$b`:                         "does not know the shell",
	} {
		_, verr := quoteRunArgs(pastequote.Unknown, []string{"echo", word})
		if verr == nil || !strings.Contains(verr.Message, "word 2 ") || !strings.Contains(verr.Message, want) {
			t.Errorf("ASSERTION: %q is refused with %v, want the reason %q", word, verr, want)
		}
	}
}

// TestASavedFileReachesThePromptAsOnePath: the paste folder can have a space
// in its path.
func TestASavedFileReachesThePromptAsOnePath(t *testing.T) {
	d, _, sess, _, _, b := queueFixture(t)
	dir := filepath.Join(t.TempDir(), "run dir", "paste")
	d.pastes.dir = func() (string, error) { return dir, nil }
	var target WindowState
	for _, w := range sess.GetState().Windows {
		if w.ID == b {
			target = w
		}
	}
	png := []byte("\x89PNG\r\n\x1a\n0000")
	typed, err := d.composeQueued(sess, &target, &queueEntry{parts: []queuePart{{Kind: queuePartText, Text: "see "}, {Kind: queuePartImage, N: 1, Data: png}}})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(typed, "")
	if !strings.Contains(text, "'"+dir+"/") || !strings.Contains(text, ".png'") {
		t.Errorf("ASSERTION: the prompt gets %q, want the path in quotes", text)
	}
}
