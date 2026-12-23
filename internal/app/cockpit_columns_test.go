package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

// TestAProgramNameNeverTouchesTheNextColumn: at every width of the screen, an
// empty cell follows the program of an agent row, cut or whole. At 160 columns
// "antigravity" is whole, with its session beside it.
//
// Negative control: with ckProgram cutting to the whole column, the cut name
// touches the session.
func TestAProgramNameNeverTouchesTheNextColumn(t *testing.T) {
	for _, sess := range []string{"e2e-home", "crew"} {
		t.Run(sess, func(t *testing.T) { programColumn(t, sess) })
	}
}

func programColumn(t *testing.T, sess string) {
	t.Helper()
	m := inboxOS(t, zeroSettle())
	m.SessionName = sess
	m.Windows[0].AgentHarness, m.Windows[0].AgentState = "antigravity", "needs_input"
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{item("1", session.AttentionApproval, sess, "w-1", "Bash command", time.Now().UnixNano())}})
	m.OpenInbox("")
	for width := 70; width <= 220; width++ {
		m.Width, m.Height = width, 45
		frame, _, _ := m.renderInbox()
		found := false
		for line := range strings.Lines(ansi.Strip(frame)) {
			before, rest, ok := strings.Cut(line, "w-1  ")
			if !ok || found || ansi.StringWidth(before) > 6 {
				continue
			}
			rest = strings.TrimLeft(rest, " ")
			if !strings.HasPrefix(rest, "ant") {
				continue
			}
			found = true
			program, _, _ := strings.Cut(rest, " ")
			if program != "antigravity" && !strings.HasSuffix(program, "…") {
				t.Fatalf("width %d: the program touches the next column: %q", width, line)
			}
			if after := strings.TrimLeft(strings.TrimPrefix(rest, program), " "); width == 160 && (program != "antigravity" || !strings.HasPrefix(after, sess)) {
				t.Fatalf("width %d: the program is not whole beside its session: %q", width, line)
			}
		}
		if !found {
			t.Fatalf("width %d: no row with the program:\n%s", width, ansi.Strip(frame))
		}
	}
}
