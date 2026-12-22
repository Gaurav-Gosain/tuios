package session

// Tries from the access-break review that did not break. They pass, and they
// keep the rows of the threats table that they cover.

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
)

// TestBreakTriedHiddenCharactersInTheAgentsWords: a reason with a right to
// left mark, an isolate, a zero width space or a line separator is refused, and
// a pane title that holds them reaches the dialog without them.
func TestBreakTriedHiddenCharactersInTheAgentsWords(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	for _, r := range []string{"\u202e", "\u2066", "\u200f", "\u200b", "\u2028", "\x1b[31m", "\r"} {
		reason := "Restart" + r + " the dev server"
		if resp := f.as(pane, "request-access", map[string]any{"access": "write", "reason": reason, "wait": false}); resp["error"] == nil {
			t.Errorf("a reason with %q was taken: %v", r, resp["result"])
		}
	}
	pty, err := f.d.resolvePTYForTarget(f.sess, pane)
	if err != nil {
		t.Fatal(err)
	}
	feedVT(t, pty, "\x1b]0;le\u202ead\u200b\u2066x\x07")
	f.until("the title is set", func() bool {
		w, _ := findWindowState(f.sess.GetState(), pane)
		return strings.HasPrefix(w.Title, "le")
	})
	it := f.item(f.open(pane, "write"))
	if !invisible.Printable(it.Name) || strings.ContainsAny(it.Name, "\u202e\u200b\u2066") {
		t.Errorf("the dialog gets the name %q", it.Name)
	}
}
