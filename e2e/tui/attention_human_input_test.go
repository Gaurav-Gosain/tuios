package tuie2e

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// TestListAttentionReportsHumanInput checks the human_input_at field of
// list-attention, which guios reads to keep its notifications quiet while
// the person types at a terminal. Typing in an attached TUI moves it, and
// text that a tool sends to a pane does not.
//
// How this could pass wrongly, written down first:
//   - The field could hold the time of the listing, not of the input. The
//     value after the typing must be before the listing that reports it,
//     and must not move while nobody types.
//   - Any traffic could move it. send-text from the CLI must leave it alone.
//
// Negative controls in NEGATIVE_CONTROLS.md.
func TestListAttentionReportsHumanInput(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	term := startIn(t, base, startOpts{cols: 120, rows: 36, args: []string{"new", "e2e-human"}})
	waitBoot(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 1, "first window")
	renameWindow(t, term, "TYPED")
	enterTerminalMode(t, term)

	inputAt := func() int64 {
		t.Helper()
		out, err := tuiosCLI(t, base, "list-attention", "--json")
		if err != nil {
			t.Fatalf("list-attention: %v\n%s", err, out)
		}
		var res struct {
			HumanInputAt int64 `json:"human_input_at"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("list-attention: %v\n%s", err, out)
		}
		return res.HumanInputAt
	}

	before := time.Now().UnixNano()
	runInShell(t, term, "echo TYP''ED", "TYPED", shellTimeout)
	var typed int64
	var seen time.Time
	waitUntil(t, "human_input_at settles after the typing, which the client's activity report may reach after the keys", uiTimeout, func() (bool, string) {
		if got := inputAt(); got != typed {
			typed, seen = got, time.Now()
		}
		return time.Since(seen) >= 100*time.Millisecond, fmt.Sprintf("human_input_at %d", typed)
	})
	after := time.Now().UnixNano()
	if typed < before || typed > after {
		t.Fatalf("human_input_at %d is not the typing, between %d and %d", typed, before, after)
	}

	stayTrue(t, "human_input_at stays put while nobody types", 300*time.Millisecond, func() (bool, string) {
		got := inputAt()
		return got == typed, fmt.Sprintf("human_input_at moved from %d to %d", typed, got)
	})

	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-human", "-w", "TYPED", "echo SE''NT\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	if err := term.WaitForText("SENT", shellTimeout); err != nil {
		t.Fatalf("the sent text did not run: %v\n%s", err, term.Snapshot())
	}
	if got := inputAt(); got != typed {
		t.Fatalf("send-text moved human_input_at from %d to %d", typed, got)
	}
}
